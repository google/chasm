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

import "log"

// Logger defines the interface required by the Chasm FSM engine.
type Logger interface {
	Infof(format string, v ...interface{})
	Warningf(format string, v ...interface{})
	Errorf(format string, v ...interface{})
	Debugf(format string, v ...interface{})
}

// DefaultLogger is a simple wrapper around standard library log.
type DefaultLogger struct {
	Debug bool
}

// Infof prints info message.
func (l *DefaultLogger) Infof(format string, v ...interface{}) {
	log.Printf("[INFO] "+format, v...)
}

// Warningf prints warning message.
func (l *DefaultLogger) Warningf(format string, v ...interface{}) {
	log.Printf("[WARN] "+format, v...)
}

// Errorf prints error message.
func (l *DefaultLogger) Errorf(format string, v ...interface{}) {
	log.Printf("[ERROR] "+format, v...)
}

// Debugf prints debug message if debug is enabled.
func (l *DefaultLogger) Debugf(format string, v ...interface{}) {
	if l.Debug {
		log.Printf("[DEBUG] "+format, v...)
	}
}

var logger Logger = &DefaultLogger{}

// SetLogger sets the active logger for the chasm package.
func SetLogger(l Logger) {
	logger = l
}
