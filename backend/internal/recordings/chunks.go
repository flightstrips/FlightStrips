package recordings

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/klauspost/compress/zstd"
)

const (
	// compactAfterEvents bounds the raw tail of a recording in progress. Plugin
	// batches are small (about a second of traffic), so compressing each batch
	// on its own would barely shrink it; the tail collects enough reports for
	// zstd to find the repetition between them.
	compactAfterEvents = 2000
	// importChunkEvents sizes the chunks of an uploaded log.
	importChunkEvents = 5000
	// chunkTargetBytes caps a chunk's uncompressed JSON regardless of event
	// count, so a tail of unusually large reports still splits into chunks
	// well inside maxChunkBytes.
	chunkTargetBytes = 8 << 20
	// maxChunkBytes guards decompression of a corrupt or hostile chunk.
	maxChunkBytes = 64 << 20
)

// EncodeAll and DecodeAll are safe for concurrent use.
var (
	chunkEncoder, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
	chunkDecoder, _ = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(maxChunkBytes), zstd.WithDecoderConcurrency(0))
)

type chunk struct {
	firstAt, lastAt int64
	count, rawBytes int
	callsigns       []string
	blob            []byte
}

// splitChunks compresses events, in order, as JSON arrays of at most
// maxEvents events and about chunkTargetBytes each.
func splitChunks(events []Event, maxEvents int) ([]chunk, error) {
	var piece bytes.Buffer
	encoder := json.NewEncoder(&piece)
	// HTML escaping would store each <, > and & in six bytes.
	encoder.SetEscapeHTML(false)
	var chunks []chunk
	raw := []byte{'['}
	first := 0
	seal := func(end int) {
		raw = append(raw, ']')
		chunks = append(chunks, newChunk(events[first:end], raw))
		raw, first = append(raw[:0], '['), end
	}
	for i, e := range events {
		piece.Reset()
		if err := encoder.Encode(e); err != nil {
			return nil, err
		}
		encoded := bytes.TrimSuffix(piece.Bytes(), []byte{'\n'})
		if i > first && (i-first >= maxEvents || len(raw)+len(encoded)+2 > chunkTargetBytes) {
			seal(i)
		}
		if i > first {
			raw = append(raw, ',')
		}
		raw = append(raw, encoded...)
	}
	if first < len(events) {
		seal(len(events))
	}
	return chunks, nil
}

func newChunk(events []Event, raw []byte) chunk {
	c := describeEvents(events)
	c.rawBytes = len(raw)
	c.blob = chunkEncoder.EncodeAll(raw, make([]byte, 0, len(raw)/8))
	return c
}

// describeEvents fills in what a chunk's row says about its events.
func describeEvents(events []Event) chunk {
	c := chunk{firstAt: events[0].Time, lastAt: events[0].Time, count: len(events), callsigns: []string{}}
	for _, e := range events {
		c.firstAt = min(c.firstAt, e.Time)
		c.lastAt = max(c.lastAt, e.Time)
		if e.Type == "position" && e.Callsign != "" {
			c.callsigns = append(c.callsigns, e.Callsign)
		}
	}
	slices.Sort(c.callsigns)
	c.callsigns = slices.Compact(c.callsigns)
	return c
}

// encodePackedChunk compresses events in the packed form of older recordings.
func encodePackedChunk(events []Event) []byte {
	return chunkEncoder.EncodeAll(append([]byte{packedRadarVersion}, packRadar(events)...), nil)
}

// packExactly encodes events and refuses the result unless it reads back the same.
func packExactly(events []Event, encode func([]Event) []byte) ([]byte, error) {
	blob := encode(events)
	restored, err := decodeChunk(blob)
	if err != nil {
		return nil, err
	}
	return blob, sameEvents(events, restored)
}

// decodeChunk reads both forms: a JSON array, or packed radar behind its version.
func decodeChunk(blob []byte) ([]Event, error) {
	raw, err := chunkDecoder.DecodeAll(blob, nil)
	if err != nil {
		return nil, fmt.Errorf("decompress recording chunk: %w", err)
	}
	if len(raw) > 0 && raw[0] == packedRadarVersion {
		return unpackRadar(raw[1:])
	}
	var events []Event
	if err = json.Unmarshal(raw, &events); err != nil {
		return nil, fmt.Errorf("decode recording chunk: %w", err)
	}
	return events, nil
}

// appendChunks stores events as the recording's next chunks. The caller holds
// the recording row lock, so chunk numbers cannot race.
func appendChunks(ctx context.Context, tx pgx.Tx, id string, events []Event, maxEvents int) error {
	chunks, err := splitChunks(events, maxEvents)
	if err != nil {
		return err
	}
	for _, c := range chunks {
		_, err = tx.Exec(ctx, `INSERT INTO controller_recording_chunks(recording_id,chunk,first_at,last_at,event_count,raw_bytes,callsigns,events)
            SELECT $1,COALESCE(max(chunk)+1,0),$2,$3,$4,$5,$6,$7 FROM controller_recording_chunks WHERE recording_id=$1`,
			id, c.firstAt, c.lastAt, c.count, c.rawBytes, c.callsigns, c.blob)
		if err != nil {
			return err
		}
	}
	return nil
}

// compactTail moves a recording's raw tail into a compressed chunk once it is
// large enough, or unconditionally when the recording has ended.
func compactTail(ctx context.Context, tx pgx.Tx, id string, force bool) error {
	if !force {
		var tail int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM controller_recording_events WHERE recording_id=$1`, id).Scan(&tail); err != nil {
			return err
		}
		if tail < compactAfterEvents {
			return nil
		}
	}
	rows, err := tx.Query(ctx, `DELETE FROM controller_recording_events WHERE recording_id=$1
        RETURNING id,happened_at,event_type,COALESCE(callsign,''),data`, id)
	if err != nil {
		return err
	}
	type tailEvent struct {
		id    int64
		event Event
	}
	var tail []tailEvent
	for rows.Next() {
		var t tailEvent
		if err = rows.Scan(&t.id, &t.event.Time, &t.event.Type, &t.event.Callsign, &t.event.Data); err != nil {
			rows.Close()
			return err
		}
		tail = append(tail, t)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	// RETURNING has no defined order; arrival order is the id order.
	slices.SortFunc(tail, func(a, b tailEvent) int { return cmp.Compare(a.id, b.id) })
	events := make([]Event, len(tail))
	for i, t := range tail {
		events[i] = t.event
	}
	return appendChunks(ctx, tx, id, events, len(events))
}
