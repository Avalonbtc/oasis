package store

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"
)

// MetricBlockCodecGzipJSON identifies codec v1: gzipped JSON array of [offset_sec, data] tuples.
const MetricBlockCodecGzipJSON int16 = 1

// BlockSample represents a single sample inside a 1-hour metric block.
type BlockSample struct {
	OffsetSec uint16
	Data      json.RawMessage
}

// DecodedBlockSample holds a reconstructed absolute timestamp and JSON payload.
type DecodedBlockSample struct {
	ObservedAt time.Time
	Data       json.RawMessage
}

func normalizeBlockSamples(samples []BlockSample) []BlockSample {
	if len(samples) == 0 {
		return nil
	}
	byOff := make(map[uint16]json.RawMessage, len(samples))
	for _, s := range samples {
		off := s.OffsetSec
		if off > 3599 {
			off = 3599
		}
		if len(s.Data) == 0 {
			byOff[off] = json.RawMessage("null")
		} else {
			byOff[off] = s.Data
		}
	}
	out := make([]BlockSample, 0, len(byOff))
	for off, data := range byOff {
		out = append(out, BlockSample{OffsetSec: off, Data: data})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].OffsetSec < out[j].OffsetSec })
	return out
}

// EncodeMetricBlock sorts, deduplicates by offset second, and gzip-compresses samples.
func EncodeMetricBlock(samples []BlockSample) ([]byte, int, error) {
	norm := normalizeBlockSamples(samples)
	if len(norm) == 0 {
		return nil, 0, nil
	}
	tuples := make([][2]json.RawMessage, len(norm))
	for i, s := range norm {
		offBytes, _ := json.Marshal(s.OffsetSec)
		tuples[i] = [2]json.RawMessage{offBytes, s.Data}
	}
	raw, err := json.Marshal(tuples)
	if err != nil {
		return nil, 0, fmt.Errorf("marshal metric block: %w", err)
	}
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, 0, err
	}
	if _, err := zw.Write(raw); err != nil {
		_ = zw.Close()
		return nil, 0, err
	}
	if err := zw.Close(); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), len(norm), nil
}

// DecodeMetricBlockRaw decompresses a block payload into raw [offset, data] samples.
func DecodeMetricBlockRaw(payload []byte) ([]BlockSample, error) {
	if len(payload) == 0 {
		return nil, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("open gzip metric block: %w", err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(io.LimitReader(zr, 4*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read gzip metric block: %w", err)
	}
	var tuples [][2]json.RawMessage
	if err := json.Unmarshal(raw, &tuples); err != nil {
		return nil, fmt.Errorf("unmarshal metric block: %w", err)
	}
	out := make([]BlockSample, 0, len(tuples))
	for _, t := range tuples {
		var off uint16
		if err := json.Unmarshal(t[0], &off); err != nil {
			continue
		}
		out = append(out, BlockSample{OffsetSec: off, Data: t[1]})
	}
	return out, nil
}

// DecodeMetricBlock reconstructs absolute UTC timestamps relative to bucketHour.
func DecodeMetricBlock(bucketHour time.Time, payload []byte) ([]DecodedBlockSample, error) {
	raw, err := DecodeMetricBlockRaw(payload)
	if err != nil {
		return nil, err
	}
	base := bucketHour.UTC().Truncate(time.Hour)
	out := make([]DecodedBlockSample, len(raw))
	for i, s := range raw {
		out[i] = DecodedBlockSample{
			ObservedAt: base.Add(time.Duration(s.OffsetSec) * time.Second),
			Data:       s.Data,
		}
	}
	return out, nil
}

// MergeMetricBlock merges new samples onto an existing encoded block (deduplicating by offset_sec).
func MergeMetricBlock(existing []byte, added []BlockSample) ([]byte, int, error) {
	if len(existing) == 0 {
		return EncodeMetricBlock(added)
	}
	prev, err := DecodeMetricBlockRaw(existing)
	if err != nil {
		return EncodeMetricBlock(added)
	}
	combined := make([]BlockSample, 0, len(prev)+len(added))
	combined = append(combined, prev...)
	combined = append(combined, added...)
	return EncodeMetricBlock(combined)
}
