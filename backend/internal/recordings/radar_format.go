package recordings

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Radar reports repeat almost everything: one aircraft sends the same JSON with
// a few numbers changed a little. General compression cannot see that a number
// moved slightly, so the packed form takes each report apart: its text without
// the numbers is stored once, and each number is stored as the difference from
// the value the same aircraft's previous two such reports predict.
//
// The form is exact: unpackRadar returns the same bytes packRadar was given.
//
// Layout, all numbers varints: event count, texts, callsigns, series, then per
// event its time and series, then per number position and series a column.

const (
	// packedRadarVersion precedes packed radar in a chunk. JSON never starts with it.
	packedRadarVersion = 1
	// numberMark stands for a number in a report's text. JSON never contains it.
	numberMark = 0
	// columnText marks a column whose numbers are stored as they were written.
	columnText = 255
	// maxDecimals bounds the decimals a column may have as integers.
	maxDecimals = 18
)

var errRadarFormat = errors.New("malformed packed radar")

// splitNumbers replaces each number outside strings with numberMark.
func splitNumbers(data []byte) (text []byte, numbers []string) {
	text = make([]byte, 0, len(data))
	quoted := false
	for i := 0; i < len(data); {
		c := data[i]
		switch {
		case quoted && c == '\\' && i+1 < len(data):
			text = append(text, c, data[i+1])
			i += 2
			continue
		case c == '"':
			quoted = !quoted
		case !quoted && (c == '-' || c >= '0' && c <= '9'):
			end := i + 1
			for end < len(data) && (data[end] >= '0' && data[end] <= '9' || data[end] == '.' || data[end] == 'e' || data[end] == 'E' || data[end] == '+' || data[end] == '-') {
				end++
			}
			text = append(text, numberMark)
			numbers = append(numbers, string(data[i:end]))
			i = end
			continue
		}
		text = append(text, c)
		i++
	}
	return text, numbers
}

// parseDecimal reads a plain decimal as an integer with a count of decimals.
func parseDecimal(number string) (value int64, decimals int, ok bool) {
	digits := number
	for i := range len(number) {
		if number[i] == '.' {
			decimals = len(number) - i - 1
			digits = number[:i] + number[i+1:]
			break
		}
	}
	if decimals > maxDecimals {
		return 0, 0, false
	}
	value, err := strconv.ParseInt(digits, 10, 64)
	return value, decimals, err == nil
}

// appendDecimal writes value with up to the given decimals, without trailing zeros.
func appendDecimal(b []byte, value int64, decimals int) []byte {
	var buffer [24]byte
	magnitude := uint64(value)
	if value < 0 {
		b = append(b, '-')
		magnitude = -magnitude
	}
	for decimals > 0 && magnitude%10 == 0 {
		magnitude /= 10
		decimals--
	}
	digits := strconv.AppendUint(buffer[:0], magnitude, 10)
	if decimals == 0 {
		return append(b, digits...)
	}
	for len(digits) <= decimals {
		digits = slices.Insert(digits, 0, '0')
	}
	b = append(b, digits[:len(digits)-decimals]...)
	b = append(b, '.')
	return append(b, digits[len(digits)-decimals:]...)
}

func appendText(b []byte, s string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

func appendColumn(b []byte, numbers []string) []byte {
	values, places, most := make([]int64, len(numbers)), make([]int, len(numbers)), 0
	exact := true
	for i, number := range numbers {
		var ok bool
		values[i], places[i], ok = parseDecimal(number)
		exact = exact && ok
		most = max(most, places[i])
	}
	for i := 0; exact && i < len(numbers); i++ {
		for ; places[i] < most && exact; places[i]++ {
			next := values[i] * 10
			exact = next/10 == values[i]
			values[i] = next
		}
		exact = exact && string(appendDecimal(nil, values[i], most)) == numbers[i]
	}
	if !exact {
		b = append(b, columnText)
		for _, number := range numbers {
			b = appendText(b, number)
		}
		return b
	}
	b = append(b, byte(most))
	var last, step int64
	for _, value := range values {
		b = binary.AppendVarint(b, value-last-step)
		last, step = value, value-last
	}
	return b
}

type radarText struct{ kind, text string }

// radarSeries is the reports of one callsign that differ only in their numbers.
// Reports with another text have their own series, so a cleared altitude is
// never compared with a coordinate that happens to stand in the same place.
type radarSeries struct{ callsign, text int }

func packRadar(events []Event) []byte {
	var texts []radarText
	var callsigns []string
	var series []radarSeries
	var columns [][][]string
	textIDs, callsignIDs, seriesIDs := map[radarText]int{}, map[string]int{}, map[radarSeries]int{}
	var times, which []byte
	var previous int64
	for _, e := range events {
		body, numbers := splitNumbers(e.Data)
		text := radarText{e.Type, string(body)}
		t, ok := textIDs[text]
		if !ok {
			t = len(texts)
			textIDs[text] = t
			texts = append(texts, text)
		}
		c, ok := callsignIDs[e.Callsign]
		if !ok {
			c = len(callsigns)
			callsignIDs[e.Callsign] = c
			callsigns = append(callsigns, e.Callsign)
		}
		key := radarSeries{c, t}
		n, ok := seriesIDs[key]
		if !ok {
			n = len(series)
			seriesIDs[key] = n
			series = append(series, key)
			columns = append(columns, make([][]string, len(numbers)))
		}
		times = binary.AppendVarint(times, e.Time-previous)
		previous = e.Time
		which = binary.AppendUvarint(which, uint64(n))
		for i, number := range numbers {
			columns[n][i] = append(columns[n][i], number)
		}
	}
	b := binary.AppendUvarint(nil, uint64(len(events)))
	b = binary.AppendUvarint(b, uint64(len(texts)))
	for _, t := range texts {
		b = appendText(appendText(b, t.kind), t.text)
	}
	b = binary.AppendUvarint(b, uint64(len(callsigns)))
	for _, c := range callsigns {
		b = appendText(b, c)
	}
	b = binary.AppendUvarint(b, uint64(len(series)))
	for _, k := range series {
		b = binary.AppendUvarint(binary.AppendUvarint(b, uint64(k.callsign)), uint64(k.text))
	}
	b = append(append(b, times...), which...)
	// One number position after the other: similar columns compress together.
	for i, more := 0, true; more; i++ {
		more = false
		for _, c := range columns {
			if i < len(c) {
				b, more = appendColumn(b, c[i]), true
			}
		}
	}
	return b
}

type radarReader struct {
	b   []byte
	bad bool
}

func (r *radarReader) uvarint() uint64 {
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.bad, r.b = true, nil
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *radarReader) varint() int64 {
	v, n := binary.Varint(r.b)
	if n <= 0 {
		r.bad, r.b = true, nil
		return 0
	}
	r.b = r.b[n:]
	return v
}

// index reads a position in a list of the given length.
func (r *radarReader) index(length int) int {
	v := r.uvarint()
	if v >= uint64(length) {
		r.bad, r.b = true, nil
		return 0
	}
	return int(v)
}

// count reads a number of items that each take at least one byte.
func (r *radarReader) count() int {
	v := r.uvarint()
	if v > uint64(len(r.b)) {
		r.bad, r.b = true, nil
		return 0
	}
	return int(v)
}

func (r *radarReader) text() string {
	n := r.count()
	s := string(r.b[:n])
	r.b = r.b[n:]
	return s
}

func unpackRadar(packed []byte) ([]Event, error) {
	r := &radarReader{b: packed}
	events := make([]Event, r.count())
	texts := make([]radarText, r.count())
	for i := range texts {
		texts[i] = radarText{r.text(), r.text()}
	}
	callsigns := make([]string, r.count())
	for i := range callsigns {
		callsigns[i] = r.text()
	}
	type column struct {
		decimals int
		values   []int64
		written  []string
	}
	series := make([]radarSeries, r.count())
	columns := make([][]column, len(series))
	for i := range series {
		series[i] = radarSeries{r.index(len(callsigns)), r.index(len(texts))}
		if r.bad {
			return nil, errRadarFormat
		}
		columns[i] = make([]column, strings.Count(texts[series[i].text].text, string(rune(numberMark))))
	}
	var at int64
	for i := range events {
		at += r.varint()
		events[i].Time = at
	}
	which, sizes := make([]int, len(events)), make([]int, len(series))
	for i := range which {
		which[i] = r.index(len(series))
		if r.bad {
			return nil, errRadarFormat
		}
		sizes[which[i]]++
	}
	for i, more := 0, true; more; i++ {
		more = false
		for n := range columns {
			if i >= len(columns[n]) {
				continue
			}
			more = true
			if len(r.b) == 0 {
				return nil, errRadarFormat
			}
			k := column{decimals: int(r.b[0])}
			r.b = r.b[1:]
			switch {
			case k.decimals == columnText:
				k.written = make([]string, sizes[n])
				for j := range k.written {
					k.written[j] = r.text()
				}
			case k.decimals <= maxDecimals:
				k.values = make([]int64, sizes[n])
				var last, step int64
				for j := range k.values {
					step += r.varint()
					last += step
					k.values[j] = last
				}
			default:
				return nil, errRadarFormat
			}
			columns[n][i] = k
		}
	}
	if r.bad || len(r.b) != 0 {
		return nil, errRadarFormat
	}
	var data []byte
	for i := range events {
		own := series[which[i]]
		t := texts[own.text]
		data = data[:0]
		n := 0
		for j := range len(t.text) {
			if t.text[j] != numberMark {
				data = append(data, t.text[j])
				continue
			}
			k := &columns[which[i]][n]
			n++
			if k.written != nil {
				data, k.written = append(data, k.written[0]...), k.written[1:]
			} else {
				data, k.values = appendDecimal(data, k.values[0], k.decimals), k.values[1:]
			}
		}
		events[i].Type, events[i].Callsign = t.kind, callsigns[own.callsign]
		if len(data) > 0 {
			events[i].Data = bytes.Clone(data)
		}
	}
	return events, nil
}

// sameEvents reports the first difference between two lists of reports.
func sameEvents(a, b []Event) error {
	if len(a) != len(b) {
		return fmt.Errorf("%d events instead of %d", len(b), len(a))
	}
	for i := range a {
		if a[i].Time != b[i].Time || a[i].Type != b[i].Type || a[i].Callsign != b[i].Callsign || !bytes.Equal(a[i].Data, b[i].Data) {
			return fmt.Errorf("event %d differs", i)
		}
	}
	return nil
}
