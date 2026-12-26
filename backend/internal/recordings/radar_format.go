package recordings

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
)

// Radar reports repeat almost everything: one aircraft sends the same JSON with
// a few numbers changed a little. General compression cannot see that a number
// moved slightly, so the packed form takes each report apart: its text without
// the numbers is stored once, and each number is stored as the difference from
// the value the same aircraft's previous two reports predict.
//
// The form is exact: unpackRadar returns the same bytes packRadar was given.
//
// Layout, all numbers varints: event count, texts, callsigns, then per event
// its time, callsign and text, then per callsign and number position a column.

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

func packRadar(events []Event) []byte {
	var texts []radarText
	var callsigns []string
	textIDs, callsignIDs := map[radarText]int{}, map[string]int{}
	var columns [][][]string
	lastText := []int{}
	var times, who, what []byte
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
			columns = append(columns, nil)
			lastText = append(lastText, -1)
		}
		times = binary.AppendVarint(times, e.Time-previous)
		previous = e.Time
		who = binary.AppendUvarint(who, uint64(c))
		// Zero: the same text as this callsign's previous report.
		if lastText[c] == t {
			what = append(what, 0)
		} else {
			what = binary.AppendUvarint(what, uint64(t)+1)
			lastText[c] = t
		}
		for i, number := range numbers {
			if i == len(columns[c]) {
				columns[c] = append(columns[c], nil)
			}
			columns[c][i] = append(columns[c][i], number)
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
	b = append(append(append(b, times...), who...), what...)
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
	marks := make([]int, len(texts))
	for i := range texts {
		texts[i] = radarText{r.text(), r.text()}
		for j := range len(texts[i].text) {
			if texts[i].text[j] == numberMark {
				marks[i]++
			}
		}
	}
	callsigns := make([]string, r.count())
	for i := range callsigns {
		callsigns[i] = r.text()
	}
	var at int64
	for i := range events {
		at += r.varint()
		events[i].Time = at
	}
	who, what := make([]int, len(events)), make([]int, len(events))
	for i := range who {
		if who[i] = int(r.uvarint()); r.bad || who[i] < 0 || who[i] >= len(callsigns) {
			return nil, errRadarFormat
		}
		events[i].Callsign = callsigns[who[i]]
	}
	lastText := make([]int, len(callsigns))
	sizes := make([][]int, len(callsigns))
	for i := range what {
		c := who[i]
		if t := r.uvarint(); t > 0 {
			lastText[c] = int(t)
		}
		what[i] = lastText[c] - 1
		if r.bad || what[i] < 0 || what[i] >= len(texts) {
			return nil, errRadarFormat
		}
		for j := range marks[what[i]] {
			if j == len(sizes[c]) {
				sizes[c] = append(sizes[c], 0)
			}
			sizes[c][j]++
		}
	}
	type column struct {
		decimals int
		values   []int64
		written  []string
	}
	columns := make([][]column, len(callsigns))
	for i, more := 0, true; more; i++ {
		more = false
		for c := range columns {
			if i >= len(sizes[c]) {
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
				k.written = make([]string, sizes[c][i])
				for j := range k.written {
					k.written[j] = r.text()
				}
			case k.decimals <= maxDecimals:
				k.values = make([]int64, sizes[c][i])
				var last, step int64
				for j := range k.values {
					step += r.varint()
					last += step
					k.values[j] = last
				}
			default:
				return nil, errRadarFormat
			}
			columns[c] = append(columns[c], k)
		}
	}
	if r.bad || len(r.b) != 0 {
		return nil, errRadarFormat
	}
	var data []byte
	for i := range events {
		t := texts[what[i]]
		data = data[:0]
		n := 0
		for j := range len(t.text) {
			if t.text[j] != numberMark {
				data = append(data, t.text[j])
				continue
			}
			k := &columns[who[i]][n]
			n++
			if k.written != nil {
				data, k.written = append(data, k.written[0]...), k.written[1:]
			} else {
				data, k.values = appendDecimal(data, k.values[0], k.decimals), k.values[1:]
			}
		}
		events[i].Type = t.kind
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
