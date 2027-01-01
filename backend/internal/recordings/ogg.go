package recordings

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"time"
)

// maxClipLength is a little more than the longest file the plugin writes.
const maxClipLength = 6 * time.Minute

// Opus always counts time in samples at this rate.
const opusRate = 48000

// Ogg's CRC-32: not reflected, without an initial or final inversion.
var oggTable = func() (table [256]uint32) {
	for i := range table {
		value := uint32(i) << 24
		for range 8 {
			if value&(1<<31) != 0 {
				value = value<<1 ^ 0x04c11db7
			} else {
				value <<= 1
			}
		}
		table[i] = value
	}
	return table
}()

// oggChecksum is the checksum of a page, counting its own checksum field as 0.
func oggChecksum(page []byte) (sum uint32) {
	for i, b := range page {
		if i >= 22 && i < 26 {
			b = 0
		}
		sum = sum<<8 ^ oggTable[byte(sum>>24)^b]
	}
	return sum
}

// opusDuration checks that data is one complete Ogg Opus file with a single
// mono stream, and returns how long it plays. The file goes to the browser as
// it is, so nothing else may be stored in its place.
func opusDuration(data []byte) (time.Duration, error) {
	invalid := func(reason string) (time.Duration, error) {
		return 0, fmt.Errorf("%w: not an Ogg Opus clip: %s", ErrInvalid, reason)
	}
	var serial uint32
	var preskip, position int64
	ended := false
	for page := uint32(0); len(data) > 0; page++ {
		if len(data) < 27 || string(data[:4]) != "OggS" || data[4] != 0 {
			return invalid("unreadable page")
		}
		header := 27 + int(data[26])
		if len(data) < header {
			return invalid("unreadable page")
		}
		size := header
		for _, segment := range data[27:header] {
			size += int(segment)
		}
		if len(data) < size {
			return invalid("incomplete page")
		}
		if binary.LittleEndian.Uint32(data[22:]) != oggChecksum(data[:size]) {
			return invalid("damaged page")
		}
		flags, granule, body := data[5], int64(binary.LittleEndian.Uint64(data[6:])), data[header:size]
		if ended || (flags&2 != 0) != (page == 0) || binary.LittleEndian.Uint32(data[18:]) != page {
			return invalid("pages out of order")
		}
		switch page {
		case 0:
			serial = binary.LittleEndian.Uint32(data[14:])
			if len(body) != 19 || !bytes.HasPrefix(body, []byte("OpusHead\x01\x01")) || body[18] != 0 {
				return invalid("not mono Opus")
			}
			preskip = int64(binary.LittleEndian.Uint16(body[10:]))
		case 1:
			if !bytes.HasPrefix(body, []byte("OpusTags")) {
				return invalid("no comment header")
			}
		default:
			// -1, a page on which no packet ends, is refused too: that would
			// take a packet of more than 64 KB.
			if granule < position {
				return invalid("time runs backwards")
			}
			position = granule
		}
		if binary.LittleEndian.Uint32(data[14:]) != serial {
			return invalid("more than one stream")
		}
		ended = flags&4 != 0
		data = data[size:]
	}
	samples := position - preskip
	if !ended || samples <= 0 {
		return invalid("incomplete")
	}
	// Compared before multiplying, so that it cannot overflow.
	if samples > int64(maxClipLength/time.Second)*opusRate {
		return invalid("too long")
	}
	return time.Duration(samples) * time.Second / opusRate, nil
}
