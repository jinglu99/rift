package remoteagent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

const defaultPollMaxBytes = 512 << 10

// EventLog is an append-only NDJSON file addressed by monotonic byte offsets so disconnects never lose or duplicate entries.
type EventLog struct {
	path string

	mu     sync.Mutex
	f      *os.File
	size   int64
	closed bool
	notify chan struct{}
}

// OpenEventLog creates or opens path (mode 0600) for append-only event logging.
func OpenEventLog(path string) (*EventLog, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open eventlog: %w", err)
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stat eventlog: %w", err)
	}
	return &EventLog{path: path, f: f, size: fi.Size(), notify: make(chan struct{})}, nil
}

func (l *EventLog) wakeLocked() {
	close(l.notify)
	l.notify = make(chan struct{})
}

// Append writes one complete NDJSON entry and wakes any waiting pollers.
func (l *EventLog) Append(entry LogEntry) (int64, error) {
	b, err := json.Marshal(entry)
	if err != nil {
		return 0, fmt.Errorf("marshal eventlog entry: %w", err)
	}
	b = append(b, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return l.size, nil
	}
	n, err := l.f.Write(b)
	if err != nil {
		return l.size, fmt.Errorf("write eventlog: %w", err)
	}
	l.size += int64(n)
	l.wakeLocked()
	return l.size, nil
}

// Close marks the log closed (no further entries) and wakes all waiting pollers.
func (l *EventLog) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	l.wakeLocked()
	f := l.f
	l.mu.Unlock()
	if f != nil {
		return f.Close()
	}
	return nil
}

// Read returns entries starting at byte offset; if none are available yet it waits up to wait for new entries or close.
func (l *EventLog) Read(ctx context.Context, offset int64, maxBytes int, wait time.Duration) ([]LogEntry, int64, bool, error) {
	if offset < 0 {
		offset = 0
	}
	if maxBytes <= 0 {
		maxBytes = defaultPollMaxBytes
	}
	var deadline <-chan time.Time
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		deadline = t.C
	}
	for {
		l.mu.Lock()
		size, closed, ch := l.size, l.closed, l.notify
		l.mu.Unlock()

		if offset < size {
			entries, next, err := l.readSlice(offset, maxBytes)
			if err != nil {
				return nil, offset, closed, err
			}
			l.mu.Lock()
			closed = l.closed
			l.mu.Unlock()
			return entries, next, closed && next >= size, nil
		}
		if closed || wait <= 0 {
			return nil, offset, closed, nil
		}
		select {
		case <-ch:
		case <-deadline:
			l.mu.Lock()
			closed = l.closed
			l.mu.Unlock()
			return nil, offset, closed, nil
		case <-ctx.Done():
			return nil, offset, false, ctx.Err()
		}
	}
}

func (l *EventLog) readSlice(offset int64, maxBytes int) ([]LogEntry, int64, error) {
	rf, err := os.Open(l.path)
	if err != nil {
		return nil, offset, fmt.Errorf("read eventlog: %w", err)
	}
	defer rf.Close()
	if _, err := rf.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, fmt.Errorf("seek eventlog: %w", err)
	}
	r := bufio.NewReaderSize(rf, 64<<10)
	var (
		out   []LogEntry
		bytes int
		cur   = offset
	)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			cur += int64(len(line))
			bytes += len(line)
			var entry LogEntry
			if jerr := json.Unmarshal(line[:len(line)-1], &entry); jerr == nil {
				out = append(out, entry)
			}
			if bytes >= maxBytes {
				break
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, cur, fmt.Errorf("scan eventlog: %w", err)
		}
	}
	return out, cur, nil
}
