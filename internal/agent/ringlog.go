package agent

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// DefaultRingLogCap is the 256 KiB in-memory ring buffer size.
	DefaultRingLogCap = 256 * 1024
	// DefaultLogRotateBytes is the 16 MiB O_APPEND rolling file threshold.
	DefaultLogRotateBytes int64 = 16 * 1024 * 1024
	ringLogFlushBufBytes        = 64 * 1024
	ringLogFlushInterval        = 15 * time.Second
)

// RingLog writes PTY output into a 256 KiB memory ring buffer and a buffered O_APPEND
// rolling log file (current.log -> prev.log at 16 MiB), eliminating inplace truncate writes
// and reducing persistent flash write amplification.
type RingLog struct {
	mu        sync.Mutex
	buf       []byte
	cap       int
	pos       int
	full      bool
	dir       string
	curPath   string
	prvPath   string
	maxSize   int64
	file      *os.File
	bw        *bufio.Writer
	lastFlush time.Time
	curSize   int64
	subs      map[chan string]struct{}
}

// NewRingLog initializes a RingLog backed by dir/current.log and dir/prev.log.
func NewRingLog(dir string, ringCap int, maxFileBytes int64) (*RingLog, error) {
	if ringCap <= 0 {
		ringCap = DefaultRingLogCap
	}
	if maxFileBytes <= 0 {
		maxFileBytes = DefaultLogRotateBytes
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	rl := &RingLog{
		buf:     make([]byte, ringCap),
		cap:     ringCap,
		dir:     dir,
		curPath: filepath.Join(dir, "current.log"),
		prvPath: filepath.Join(dir, "prev.log"),
		maxSize: maxFileBytes,
		subs:    make(map[chan string]struct{}),
	}
	if err := rl.preloadLocked(); err != nil {
		// Non-fatal: continue with an empty in-memory ring if preload fails.
	}
	if err := rl.openCurrentLocked(); err != nil {
		return nil, err
	}
	return rl, nil
}

func (rl *RingLog) appendRingLocked(p []byte) {
	if len(p) == 0 {
		return
	}
	if len(p) >= rl.cap {
		copy(rl.buf, p[len(p)-rl.cap:])
		rl.pos = 0
		rl.full = true
		return
	}
	n := copy(rl.buf[rl.pos:], p)
	if n < len(p) {
		copy(rl.buf[0:], p[n:])
		rl.pos = len(p) - n
		rl.full = true
		return
	}
	rl.pos += n
	if rl.pos == rl.cap {
		rl.pos = 0
		rl.full = true
	}
}

// preloadLocked reads up to rl.cap trailing bytes from prev.log and current.log
// into the in-memory ring buffer so agent restarts/upgrades preserve recent logs.
func (rl *RingLog) preloadLocked() error {
	appendTail := func(path string, maxBytes int) {
		if maxBytes <= 0 {
			return
		}
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || info.Size() <= 0 {
			return
		}
		toRead := int64(maxBytes)
		if info.Size() < toRead {
			toRead = info.Size()
		}
		if _, err := f.Seek(info.Size()-toRead, 0); err != nil {
			return
		}
		buf := make([]byte, toRead)
		n, _ := f.Read(buf)
		rl.appendRingLocked(buf[:n])
	}

	var curSize int64
	if info, err := os.Stat(rl.curPath); err == nil {
		curSize = info.Size()
	}
	if curSize < int64(rl.cap) {
		appendTail(rl.prvPath, rl.cap-int(curSize))
	}
	appendTail(rl.curPath, rl.cap)
	return nil
}

func (rl *RingLog) openCurrentLocked() error {
	f, err := os.OpenFile(rl.curPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	rl.file = f
	rl.bw = bufio.NewWriterSize(f, ringLogFlushBufBytes)
	rl.lastFlush = time.Now()
	rl.curSize = info.Size()
	return nil
}

// Write appends p to the ring buffer, buffered rolling file, and active subscribers.
func (rl *RingLog) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()

	rl.appendRingLocked(p)

	// Rotate before crossing maxSize.
	if rl.file != nil && rl.curSize+int64(len(p)) > rl.maxSize {
		if rl.bw != nil {
			_ = rl.bw.Flush()
			rl.bw = nil
		}
		_ = rl.file.Close()
		rl.file = nil
		_ = os.Remove(rl.prvPath)
		_ = os.Rename(rl.curPath, rl.prvPath)
		_ = rl.openCurrentLocked()
	}
	if rl.bw != nil {
		n, err := rl.bw.Write(p)
		rl.curSize += int64(n)
		if err != nil {
			return n, err
		}
		if time.Since(rl.lastFlush) >= ringLogFlushInterval {
			if ferr := rl.bw.Flush(); ferr == nil {
				rl.lastFlush = time.Now()
			}
		}
	}

	if len(rl.subs) > 0 {
		chunk := string(p)
		for ch := range rl.subs {
			select {
			case ch <- chunk:
			default:
			}
		}
	}
	return len(p), nil
}

// Snapshot returns the current in-memory ring buffer content in chronological order.
func (rl *RingLog) Snapshot() string {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if !rl.full {
		return string(rl.buf[:rl.pos])
	}
	out := make([]byte, rl.cap)
	n := copy(out, rl.buf[rl.pos:])
	copy(out[n:], rl.buf[:rl.pos])
	return string(out)
}

// TailLines returns the last n lines from the ring buffer snapshot.
func (rl *RingLog) TailLines(n int) string {
	snap := []byte(rl.Snapshot())
	if n <= 0 || len(snap) == 0 {
		return string(snap)
	}
	lines := bytes.Split(snap, []byte("\n"))
	if len(lines) <= n {
		return string(snap)
	}
	return string(bytes.Join(lines[len(lines)-n:], []byte("\n")))
}

// Subscribe registers a non-blocking channel for live log chunks.
func (rl *RingLog) Subscribe() (<-chan string, func()) {
	ch := make(chan string, 64)
	rl.mu.Lock()
	rl.subs[ch] = struct{}{}
	rl.mu.Unlock()
	return ch, func() {
		rl.mu.Lock()
		if _, ok := rl.subs[ch]; ok {
			delete(rl.subs, ch)
			close(ch)
		}
		rl.mu.Unlock()
	}
}

// Close flushes and closes the underlying log file and all subscriber channels.
func (rl *RingLog) Close() error {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	for ch := range rl.subs {
		delete(rl.subs, ch)
		close(ch)
	}
	if rl.bw != nil {
		_ = rl.bw.Flush()
		rl.bw = nil
	}
	if rl.file != nil {
		err := rl.file.Close()
		rl.file = nil
		return err
	}
	return nil
}
