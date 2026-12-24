package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

const (
	maxEventsLogBytes int64 = 5 * 1024 * 1024 // 5 MiB
	maxInMemoryEvents       = 2048
)

type storedEvent struct {
	Record     protocol.EventRecord `json:"record"`
	RecordedAt time.Time            `json:"recorded_at"`
}

type memEvent struct {
	rec        protocol.EventRecord
	recordedAt time.Time // preserves Go monotonic clock reading in RAM
}

// EventLog maintains a crash-safe monotonic integer sequence counter (never wall-clock time_ns),
// an O(1) in-memory recent ring for live replay, and a bounded 5 MiB offline JSONL buffer.
type EventLog struct {
	mu           sync.Mutex
	seqPath      string
	logPath      string
	bootID       string
	seq          int64
	recent       []memEvent
	minRecentSeq int64
	notifyCh     chan struct{}
}

// NewEventLog opens or initializes the persistent event sequence counter and rolling JSONL log.
func NewEventLog(dataDir, bootID string) (*EventLog, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	el := &EventLog{
		seqPath:  filepath.Join(dataDir, "event_seq"),
		logPath:  filepath.Join(dataDir, "events.jsonl"),
		bootID:   bootID,
		notifyCh: make(chan struct{}, 1),
	}
	if raw, err := os.ReadFile(el.seqPath); err == nil {
		if parsed, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); err == nil && parsed >= 0 {
			el.seq = parsed
		}
	}
	el.loadRecentLocked()
	return el, nil
}

func (el *EventLog) loadRecentLocked() {
	f, err := os.Open(el.logPath)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var se storedEvent
		if err := json.Unmarshal(sc.Bytes(), &se); err != nil {
			continue
		}
		if se.Record.Seq > el.seq {
			el.seq = se.Record.Seq
		}
		el.recent = append(el.recent, memEvent{
			rec:        se.Record,
			recordedAt: se.RecordedAt,
		})
		if len(el.recent) > maxInMemoryEvents {
			el.recent = el.recent[len(el.recent)-maxInMemoryEvents:]
		}
	}
	if len(el.recent) > 0 {
		el.minRecentSeq = el.recent[0].rec.Seq
	}
}

// Emit allocates the next monotonic seq, appends the event to events.jsonl (without per-event
// event_seq fsync amplification), and records it in the in-memory ring with a monotonic timestamp.
func (el *EventLog) Emit(level, code, instance string, params map[string]any) (protocol.EventRecord, error) {
	el.mu.Lock()
	defer el.mu.Unlock()

	nextSeq := el.seq + 1
	now := time.Now() // carries Go monotonic clock reading
	rec := protocol.EventRecord{
		ID:       uuid.NewString(),
		Seq:      nextSeq,
		BootID:   el.bootID,
		AgeMS:    0,
		Level:    level,
		Code:     code,
		Instance: instance,
		Params:   params,
	}
	line, err := json.Marshal(storedEvent{
		Record:     rec,
		RecordedAt: now,
	})
	if err != nil {
		return rec, err
	}
	line = append(line, '\n')

	if info, err := os.Stat(el.logPath); err == nil && info.Size()+int64(len(line)) > maxEventsLogBytes {
		el.trimLocked()
	}

	f, err := os.OpenFile(el.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return rec, err
	}
	_, err = f.Write(line)
	_ = f.Close()
	if err != nil {
		return rec, err
	}

	el.seq = nextSeq
	el.recent = append(el.recent, memEvent{rec: rec, recordedAt: now})
	if len(el.recent) > maxInMemoryEvents {
		drop := len(el.recent) - maxInMemoryEvents
		el.recent = el.recent[drop:]
		el.minRecentSeq = el.recent[0].rec.Seq
	} else if el.minRecentSeq == 0 {
		el.minRecentSeq = rec.Seq
	}

	if el.notifyCh != nil {
		select {
		case el.notifyCh <- struct{}{}:
		default:
		}
	}
	return rec, nil
}

// NotifyCh returns a channel signaled whenever a new event is persisted.
func (el *EventLog) NotifyCh() <-chan struct{} {
	return el.notifyCh
}

// PendingSince returns all buffered events with seq > lastSeq, updating AgeMS monotonically.
// Uses the in-memory ring in O(log N + pending) for the common live path.
func (el *EventLog) PendingSince(lastSeq int64) []protocol.EventRecord {
	el.mu.Lock()
	defer el.mu.Unlock()

	now := time.Now()
	// Fast path: in-memory ring covers everything strictly newer than lastSeq.
	if len(el.recent) > 0 && (lastSeq >= el.minRecentSeq || el.minRecentSeq <= 1) {
		idx := sort.Search(len(el.recent), func(i int) bool {
			return el.recent[i].rec.Seq > lastSeq
		})
		if idx >= len(el.recent) {
			return nil
		}
		out := make([]protocol.EventRecord, 0, len(el.recent)-idx)
		for _, me := range el.recent[idx:] {
			rec := me.rec
			age := now.Sub(me.recordedAt).Milliseconds()
			if age < 0 {
				age = 0
			}
			rec.AgeMS = age
			out = append(out, rec)
		}
		return out
	}

	// Fallback path: scan disk JSONL when caller asks for older events evicted from RAM.
	f, err := os.Open(el.logPath)
	if err != nil {
		return nil
	}
	defer f.Close()

	var out []protocol.EventRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var se storedEvent
		if err := json.Unmarshal(sc.Bytes(), &se); err != nil {
			continue
		}
		if se.Record.Seq <= lastSeq {
			continue
		}
		age := now.Sub(se.RecordedAt).Milliseconds()
		if age < 0 {
			age = 0
		}
		se.Record.AgeMS = age
		out = append(out, se.Record)
	}
	return out
}

func (el *EventLog) trimLocked() {
	data, err := os.ReadFile(el.logPath)
	if err != nil || len(data) == 0 {
		return
	}
	// Persist current sequence counter on trim so continuity survives even if trimmed empty.
	_ = WriteFileAtomic(el.seqPath, []byte(strconv.FormatInt(el.seq, 10)+"\n"), 0o600)
	// Keep the newer half aligned to a newline boundary without allocating a string copy.
	half := data[len(data)/2:]
	if idx := bytes.IndexByte(half, '\n'); idx >= 0 {
		half = half[idx+1:]
	}
	_ = WriteFileAtomic(el.logPath, half, 0o600)
}
