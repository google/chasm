// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package chasm

import (
	"context"
	"io"
	"sync"
	"time"
)

const (
	// DefaultChunkInterval is the default chunk interval.
	DefaultChunkInterval = 100 * time.Millisecond
	// DefaultBufferSize is the default size of the primary buffer if unspecified.
	DefaultBufferSize = 1024
	// DefaultChunkSize is the default chunk size if unspecified.
	DefaultChunkSize = 128
)

// Buffer implements the read buffer for Chasm.
//
// Reading from an input stream (e.g., a slow serial line) has several quirks
// that this implementation addresses:
//
//  1. Peekable Buffer: Allows multiple read/peek operations on the same data
//     without consuming it.
//  2. Burst Aggregation: Instead of processing every tiny incoming chunk (which
//     is computationally expensive for regex matching), it waits for a burst of
//     data or a timeout before making it available.
//  3. Sliding Window: Shifts the buffer forward by a configured chunk size
//     between processing cycles.
//
// To achieve this:
//   - A background goroutine continuously reads from the input `io.Reader` and
//     pushes data chunks into a channel (providing non-blocking reads).
//   - A second goroutine aggregates these chunks. Once the accumulated data
//     is sufficient, or the chunk interval expires, the data is appended to the
//     primary buffer and signaled to the caller via the `Available` channel.
//   - Reading then pauses until the caller explicitly requests more data by
//     calling `Next()` or `Flush()`.
type Buffer struct {
	// Available is a chan which signals to callers that new data has been read. It sends the
	// newest data received.
	Available chan []byte
	// In is the reader from which the buffer is read.
	In io.Reader
	// Out is the writer for sending data from the machine.
	Out io.Writer
	// BufferSize is the maximum size of the buffer.
	BufferSize int
	// ChunkSize is the size of chunks to read from the Reader and thus how far forward to
	// read at each call to Next.
	ChunkSize int
	// ChunkInterval specifies the maximum time to wait for further data from the Reader
	// before populating the buffer.
	ChunkInterval time.Duration
	// Clock is the source of time for chunk aggregation and flush draining. If nil, the real
	// clock is used. It should be the same Clock as the Machine run against the buffer.
	Clock Clock

	mu sync.Mutex
	// b is the primary buffer.
	b []byte
	// If an error is received from the Reader, it will be stored here and made available to the
	// caller via the next Peek() once any associated data has been added to the primary buffer.
	err error

	// This lock signals that the buffer is ready to read new data.
	readNext chan struct{}

	// flushReq requests that the chunk aggregation goroutine discards any pending (uncommitted)
	// data and returns to the paused state, awaiting Next(). The goroutine closes the supplied
	// chan once done. See flushAll().
	flushReq chan chan struct{}

	done chan struct{}
}

// Passing the data and error through the channel allows handling errors at an appropriate time
// within buffer processing. Otherwise we risk passing the error up before the rest of the
// buffer has been processed.
type chunk struct {
	bytes []byte
	err   error
}

type chunks []chunk

func (c chunks) size() int {
	size := 0
	for _, chunk := range c {
		size += len(chunk.bytes)
	}
	return size
}

// Start starts the buffer internal process.
func (b *Buffer) Start(ctx context.Context) {
	if b.BufferSize == 0 {
		b.BufferSize = DefaultBufferSize
	}
	if b.ChunkSize == 0 {
		b.ChunkSize = DefaultChunkSize
	}
	if b.ChunkInterval == 0 {
		b.ChunkInterval = DefaultChunkInterval
	}
	b.b = make([]byte, 0, b.BufferSize)
	b.Available = make(chan []byte)
	b.readNext = make(chan struct{}, 1)
	b.flushReq = make(chan chan struct{})
	b.done = make(chan struct{}, 1)

	// Since data sources (like low-speed serial lines) often deliver data in
	// very small, frequent chunks (e.g., a few bytes at a time, many times per
	// second), running regex matches on every arrival would be computationally
	// expensive.
	//
	// To optimize this, we aggregate incoming chunks into a temporary buffer.
	// We only flush this temporary buffer to the primary buffer when it accumulates
	// enough data (nearing the remaining capacity) or when `ChunkInterval`
	// expires without new data.
	readChan := make(chan chunk)
	var readOK bool
	chunkBuf := make(chunks, 0, b.ChunkSize*2) // Allow it to grow a little.

	// One goroutine reads data from the Reader and writes to readChan ~forever.
	go func() {
		defer close(readChan)
		for {
			readBuf := make([]byte, b.ChunkSize)
			n, err := b.In.Read(readBuf)
			select {
			case readChan <- chunk{bytes: readBuf[:n], err: err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	// chunksToBuffer copies the current chunkbuffer to the primary buffer. This will block until the
	// client reads from Available or context is Done. It reports false if the context is Done, in
	// which case Available has been closed and the caller must stop.
	chunksToBuffer := func() bool {
		b.mu.Lock() // Lock the buffer away from callers.
		var chunksData []byte
		for _, chunk := range chunkBuf {
			if chunk.err != nil {
				b.err = chunk.err // Store any error.
			}
			chunksData = append(chunksData, chunk.bytes...)
		}
		b.b = append(b.b, chunksData...) // Copy chunk to buffer.
		chunkBuf = chunkBuf[:0]          // Empty the chunk buffer.
		readOK = false
		b.mu.Unlock() // Re-enable client buffer reads.
		select {
		case b.Available <- chunksData: // Signal client new data is available.
			return true
		case <-ctx.Done():
			close(b.Available)
			return false
		}
	}

	// discardPending services a flushAll() request: it drops any aggregated but uncommitted chunks
	// (retaining any Reader error so that it is not lost), returns to the paused state and clears
	// any stale readNext signal, so that reading only resumes on the caller's next call to Next().
	discardPending := func(ack chan struct{}) {
		b.mu.Lock()
		for _, chunk := range chunkBuf {
			if chunk.err != nil {
				b.err = chunk.err
			}
		}
		b.mu.Unlock()
		chunkBuf = chunkBuf[:0]
		readOK = false
		select {
		case <-b.readNext:
		default:
		}
		close(ack)
	}

	// Another goroutine reads chunks from readChan and puts all the chunks into a single buffer.
	go func() {
		chunkTicker := clockOrReal(b.Clock).NewTicker(b.ChunkInterval)
		defer chunkTicker.Stop()
		// in is this goroutine's view of readChan. It is set to nil once readChan is closed (after
		// the Reader returns an error such as EOF), as a closed channel is always ready and would
		// otherwise spin this loop. A nil channel is never selected.
		in := readChan
		for {
			if !readOK {
				// If not ready to read, wait for a signal.
				select {
				case <-ctx.Done():
					return
				case <-b.readNext:
					readOK = true
				case ack := <-b.flushReq:
					discardPending(ack)
					continue
				}
			}

			if in == nil {
				// The Reader has returned an error (such as EOF) and no more data will arrive. Commit
				// any pending chunks (including the error) at once, delivering one Available signal
				// per Next(), so the consumer observes the error via Peek().
				if !chunksToBuffer() {
					return
				}
				continue
			}

			select {
			case <-ctx.Done():
				return
			case ack := <-b.flushReq:
				discardPending(ack)
			case chunk, ok := <-in:
				if !ok {
					in = nil
					continue
				}
				chunkBuf = append(chunkBuf, chunk)
				b.mu.Lock()
				bLen := len(b.b)
				b.mu.Unlock()
				if sz := chunkBuf.size(); bLen+sz > b.BufferSize-b.ChunkSize {
					// The chunk buffer is already large enough, so send to the primary buffer immediately
					// instead of when the ticker expires.
					if !chunksToBuffer() {
						return
					}
				}
			case <-chunkTicker.C():
				if l := len(chunkBuf); l > 0 {
					if !chunksToBuffer() {
						return
					}
				}
			}
		}
	}()

	// This goroutine watches for context done, then performs some tidyup. When context is Done,
	// behaviour of the Buffer is undefined.
	go func() {
		select {
		case <-ctx.Done():
		}
		close(b.done)
	}()
}

// Next signals for more data to be read from the Reader. If the buffer is full, the oldest
// ChunkSize of data is first flushed.
func (b *Buffer) Next() {
	b.mu.Lock()
	var doFlush bool
	if len(b.b) >= b.BufferSize {
		doFlush = true
	}
	b.mu.Unlock()
	if doFlush {
		b.Flush(b.ChunkSize)
	}
	select {
	case <-b.done:
		// The Buffer has shut down. readNext is deliberately not closed: Next may be called again,
		// and other senders may still select on it.
	case b.readNext <- struct{}{}:
	default:
	}
}

// Flush flushes the oldest n bytes from the buffer.  If n is -1, the entire buffer is flushed.
// Callers must call Next() for further data to be read.
func (b *Buffer) Flush(n int) {
	if n == -1 {
		b.flushAll()
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case n >= len(b.b):
		// Flush the entire buffer.
		b.b = b.b[:0]
	case n < len(b.b):
		// Truncate the buffer, removing the oldest content.
		b.b = b.b[n:]
	}
}

// flushAll empties the primary buffer and drains any data still in flight between the Reader and
// the primary buffer (i.e. a chunk blocked on the read channel, or chunks aggregated but not yet
// committed). Without this, in-flight data would be released into the primary buffer by the next
// call to Next(), and matched as though it had arrived after the flush.
//
// Draining continues for as long as data keeps arriving, ending once no new data has been seen
// for two chunk intervals, or when the Buffer is done. The chunk aggregator is then returned to
// the paused state, so that (as with any Flush) reading resumes only on the next call to Next().
func (b *Buffer) flushAll() {
	defer func() {
		b.mu.Lock()
		b.b = b.b[:0]
		b.mu.Unlock()
	}()

	// Signal readNext so any blocked readChan chunk can be processed into chunkBuf -> Available.
	select {
	case <-b.done:
		return
	case b.readNext <- struct{}{}:
	default:
	}

	interval := b.ChunkInterval * 2
	if interval == 0 {
		interval = DefaultChunkInterval * 2
	}

	timer := clockOrReal(b.Clock).NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-b.done:
			return
		case data, ok := <-b.Available:
			if !ok {
				return // The Buffer has shut down.
			}
			if len(data) == 0 {
				// No data, e.g. the Reader has reached EOF and the aggregator is signalling once per
				// readNext. Re-signalling here would never end, so let the drain timer expire.
				continue
			}
			// Drain in-flight data sent to Available, reset the drain timer, and re-signal readNext
			// so that subsequent chunks are also drained.
			if !timer.Stop() {
				select {
				case <-timer.C():
				default:
				}
			}
			timer.Reset(interval)

			select {
			case b.readNext <- struct{}{}:
			default:
			}
		case <-timer.C():
			b.pauseAfterFlush()
			return
		}
	}
}

// pauseAfterFlush asks the chunk aggregator to discard pending data and pause until the next
// Next(), and waits for it to do so. Data committed to Available in the meantime is drained.
func (b *Buffer) pauseAfterFlush() {
	ack := make(chan struct{})
	for {
		select {
		case <-b.done:
			return
		case _, ok := <-b.Available:
			if !ok {
				return // The Buffer has shut down.
			}
			// The aggregator committed late data before it could take the request; discard it.
		case b.flushReq <- ack:
			select {
			case <-ack:
			case <-b.done:
			}
			return
		}
	}
}

// Peek returns the current buffer contents. If the returned error is not nil, callers should
// first process the returned data before handling the error.
func (b *Buffer) Peek() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ret := make([]byte, len(b.b))
	copy(ret, b.b)
	return ret, b.err
}

// Write writes data to the writer.
func (b *Buffer) Write(data []byte) (int, error) {
	return b.Out.Write(data)
}
