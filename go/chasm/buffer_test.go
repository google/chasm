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
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

var seededRand *rand.Rand = rand.New(
	rand.NewSource(time.Now().UnixNano()))

// testReader is a helper io.Reader for testing buffer behavior.
// It allows simulating data arrival by sending the desired byte count to the
// `generate` channel.
//   - Reading from testReader blocks if no data has been generated.
//   - It returns data up to the requested buffer size, keeping the remainder
//     in an internal send buffer.
type testReader struct {
	generate chan int
	pipe     chan []byte

	mu         sync.Mutex
	sendBuffer []byte
	readMut    sync.Mutex

	err error
}

func (t *testReader) start() {
	for {
		count, ok := <-t.generate
		if !ok {
			close(t.pipe)
			break
		}
		newBuf := make([]byte, count)
		for i := range count {
			newBuf[i] = chars[seededRand.Intn(len(chars))]
		}
		t.pipe <- newBuf
	}
}

func (t *testReader) Read(buf []byte) (int, error) {
	select {
	case newData, ok := <-t.pipe:
		if !ok {
			return 0, io.EOF
		}
		t.sendBuffer = append(t.sendBuffer, newData...)
	default:
		if len(t.sendBuffer) == 0 {
			newData := <-t.pipe
			t.sendBuffer = append(t.sendBuffer, newData...)
		}
	}

	n := copy(buf, t.sendBuffer)
	t.sendBuffer = t.sendBuffer[n:]
	return n, t.err
}

func TestBufferBasicRead(t *testing.T) {
	ctx, cancelCtx := context.WithCancel(context.Background())

	reader := &testReader{
		generate: make(chan int),
		pipe:     make(chan []byte),
	}
	go reader.start()

	b := &Buffer{
		In:            reader,
		ChunkInterval: 100 * time.Millisecond,
		BufferSize:    4 * DefaultChunkSize,
	}
	b.Start(ctx)

	time.Sleep(300 * time.Millisecond)

	d, err := b.Peek()
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if len(d) > 0 {
		t.Fatalf("Peek() returned %d bytes, want 0", len(d))
	}

	reader.generate <- b.ChunkSize
	time.Sleep(2 * b.ChunkInterval)

	d, err = b.Peek()
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if n := len(d); n != 0 {
		t.Fatalf("Peek() returned %d bytes, want 0", n)
	}

	b.Next()
	avail := <-b.Available

	d, err = b.Peek()
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if n := len(d); n != b.ChunkSize {
		t.Fatalf("Peek() returned %d bytes, want %d", n, b.ChunkSize)
	}

	if !slices.Equal(d, avail) {
		t.Fatalf("Peek() dissimilar from <- Available %s != %s", string(d), string(avail))
	}
	b.Next()

	select {
	case <-b.Available:
		t.Fatal("Got available signal when not expected")
	case <-time.After(5 * b.ChunkInterval):
	}
	d1, err := b.Peek()
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if string(d1) != string(d) {
		t.Fatalf("Peek() got=%s want=%s", string(d1), string(d))
	}

	reader.generate <- b.ChunkSize
	select {
	case <-b.Available:
	case <-time.After(5 * b.ChunkInterval):
		t.Fatal("Timed out waiting for Available signal")
	}
	d1, err = b.Peek()
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if n := len(d1); n != b.ChunkSize*2 {
		t.Fatalf("Peek() returned %d bytes, want %d", n, b.ChunkSize*2)
	}
	if !strings.HasPrefix(string(d1), string(d)) {
		t.Fatalf("Peek() got=%s want=%s", string(d1), string(d))
	}

	b.Flush(b.ChunkSize)
	d1, err = b.Peek()
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if n := len(d1); n != b.ChunkSize {
		t.Fatalf("Peek() returned %d bytes, want %d", n, b.ChunkSize*2)
	}

	b.Flush(-1)
	d1, err = b.Peek()
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if n := len(d1); n != 0 {
		t.Fatalf("Peek() returned %d bytes, want 0", n)
	}

	reader.generate <- 2 * b.BufferSize
	b.Next()

	select {
	case <-b.Available:
	case <-time.After(5 * b.ChunkInterval):
		t.Fatal("Timed out waiting for Available signal")
	}
	d1, err = b.Peek()
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if n := len(d1); n != b.BufferSize {
		t.Fatalf("Peek() returned %d bytes, want %d", n, b.BufferSize)
	}

	b.Flush(b.ChunkSize)
	b.Next()
	select {
	case <-b.Available:
	case <-time.After(5 * b.ChunkInterval):
		t.Fatal("Timed out waiting for Available signal")
	}
	d2, err := b.Peek()
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if n := len(d1); n != b.BufferSize {
		t.Fatalf("Peek() returned %d bytes, want %d", n, b.BufferSize)
	}
	if string(d2)[:3*b.ChunkSize] != string(d1)[b.ChunkSize:] {
		t.Fatalf("Peek() got=%s want=%s", string(d1), string(d2))
	}

	close(reader.generate)
	for range 3 {
		b.Next()
		select {
		case <-b.Available:
		case <-time.After(10 * b.ChunkInterval):
			t.Fatal("Timed out waiting for Available signal")
		}
	}
	d1, err = b.Peek()
	if err != io.EOF {
		t.Fatalf("Peek() expected EOF error, got %v", err)
	}
	if n := len(d1); n != b.BufferSize-b.ChunkSize {
		t.Fatalf("Peek() returned %d bytes, want %d", n, b.BufferSize)
	}

	cancelCtx()
}

func TestBufferRace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reader := &testReader{
		generate: make(chan int, 100),
		pipe:     make(chan []byte, 100),
	}
	go reader.start()

	b := &Buffer{
		In:            reader,
		ChunkInterval: 5 * time.Millisecond,
		BufferSize:    1024,
		ChunkSize:     128,
	}
	b.Start(ctx)

	var wg sync.WaitGroup
	// Goroutine that keeps generating data and calling Next.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			reader.generate <- 64
			b.Next()
			select {
			case <-b.Available:
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()

	// Goroutine that keeps Peeking.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_, _ = b.Peek()
			time.Sleep(1 * time.Millisecond)
		}
	}()

	// Goroutine that keeps Flushing.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			b.Flush(32)
			time.Sleep(2 * time.Millisecond)
		}
	}()

	wg.Wait()
}

// TestBufferFlushDrainsInFlightData verifies that Flush(-1) also discards data that is still in
// flight between the Reader and the primary buffer (e.g. accumulated during a pre_sleep), so that
// it is not released into the buffer by a subsequent Next().
func TestBufferFlushDrainsInFlightData(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reader := &testReader{
		generate: make(chan int, 10),
		pipe:     make(chan []byte, 10),
	}
	go reader.start()

	b := &Buffer{
		In:            reader,
		ChunkInterval: 20 * time.Millisecond,
		BufferSize:    1024,
		ChunkSize:     128,
	}
	b.Start(ctx)

	// Step 1: Initial Next & Read
	reader.generate <- 64
	b.Next()
	select {
	case <-b.Available:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("Timed out waiting for initial Available signal")
	}

	// Push data into reader while readOK is false (simulating pre_sleep accumulation)
	reader.generate <- 64
	time.Sleep(10 * time.Millisecond)

	// Step 2: Flush(-1) should drain in-flight data from readChan / chunkBuf
	b.Flush(-1)

	// Step 3: Call Next() to resume reading
	b.Next()
	time.Sleep(50 * time.Millisecond)

	data, err := b.Peek()
	if err != nil {
		t.Fatalf("Peek() unexpected error: %v", err)
	}
	if len(data) != 0 {
		t.Fatalf("Peek() returned %d bytes (%q), want 0 bytes after Flush(-1)", len(data), string(data))
	}
}

// TestBufferFlushAllPausesReading verifies that after Flush(-1), the Buffer does not read further
// data until Next() is called, and that a single Next() then results in a single read cycle.
func TestBufferFlushAllPausesReading(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reader := &testReader{
		generate: make(chan int, 10),
		pipe:     make(chan []byte, 10),
	}
	go reader.start()

	b := &Buffer{
		In:            reader,
		ChunkInterval: 20 * time.Millisecond,
		BufferSize:    4 * DefaultChunkSize,
		ChunkSize:     DefaultChunkSize,
	}
	b.Start(ctx)

	// Flush with nothing in flight.
	b.Flush(-1)

	// Data arriving after the flush must not be read until Next() is called.
	reader.generate <- 2 * b.BufferSize
	time.Sleep(5 * b.ChunkInterval)
	data, err := b.Peek()
	if err != nil {
		t.Fatalf("Peek() unexpected error: %v", err)
	}
	if len(data) != 0 {
		t.Fatalf("Peek() returned %d bytes before Next(), want 0", len(data))
	}

	// A single Next() results in a single read cycle, and no further reads until the next Next().
	b.Next()
	select {
	case <-b.Available:
	case <-time.After(5 * b.ChunkInterval):
		t.Fatal("Timed out waiting for Available signal")
	}
	data, err = b.Peek()
	if err != nil {
		t.Fatalf("Peek() unexpected error: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Peek() returned 0 bytes after Next(), want > 0")
	}
	select {
	case <-b.Available:
		t.Fatal("Got a second Available signal from a single Next()")
	case <-time.After(5 * b.ChunkInterval):
	}
	after, err := b.Peek()
	if err != nil {
		t.Fatalf("Peek() unexpected error: %v", err)
	}
	if len(after) != len(data) {
		t.Fatalf("Peek() returned %d bytes, want %d (buffer grew without Next())", len(after), len(data))
	}
}

// TestBufferShutdownAfterEOFDoesNotPanic verifies that cancelling the context after the Reader
// has reached EOF, with data still in the buffer, shuts the Buffer down cleanly. Previously the
// chunk aggregator could continue after closing Available and send on it again (a panic), and
// calling Next() after shutdown could send on a closed channel.
func TestBufferShutdownAfterEOFDoesNotPanic(t *testing.T) {
	for i := range 200 {
		ctx, cancel := context.WithCancel(context.Background())
		r, w := io.Pipe()
		b := &Buffer{In: r, ChunkSize: 8, BufferSize: 8, ChunkInterval: time.Millisecond}
		b.Start(ctx)
		b.Next()

		go w.Write([]byte("data"))
		select {
		case <-b.Available:
		case <-time.After(time.Second):
			t.Fatalf("iteration %d: timed out waiting for data", i)
		}
		// Leave the data in the buffer, request more, and hit EOF.
		b.Next()
		w.Close()
		time.Sleep(time.Millisecond)

		cancel()
		time.Sleep(time.Millisecond)
		// Next after shutdown must be harmless, including when called repeatedly.
		b.Next()
		b.Next()
		r.Close()
	}
}

// TestBufferFlushAllAfterEOFReturns verifies that Flush(-1) returns promptly once the Reader has
// reached EOF. After EOF, each readNext signal yields an (empty) Available signal; if flushAll
// treated those as in-flight data, it would keep re-signalling readNext and never return.
func TestBufferFlushAllAfterEOFReturns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	b := &Buffer{In: strings.NewReader("data"), ChunkInterval: 10 * time.Millisecond}
	b.Start(ctx)
	b.Next()
	select {
	case <-b.Available:
	case <-time.After(time.Second):
		t.Fatal("Timed out waiting for initial Available signal")
	}

	done := make(chan struct{})
	go func() {
		b.Flush(-1)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * b.ChunkInterval):
		t.Fatal("Flush(-1) did not return after EOF")
	}
	if data, err := b.Peek(); len(data) != 0 || err != io.EOF {
		t.Errorf("Peek() = %q, %v; want empty, EOF", data, err)
	}
}
