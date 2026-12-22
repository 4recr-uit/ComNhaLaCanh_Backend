package chat

import (
	"encoding/json"
	"unicode/utf8"
)

// maxKeyBytes bounds the raw bytes kept for one object key; longer keys never match.
const maxKeyBytes = 64

const (
	modeLead  = iota // undecided: only whitespace and a ``` fence seen so far
	modeJSON         // inside the model's JSON object
	modePlain        // not JSON: content is passed through as display text
	modeDone         // replyText finished or the JSON is malformed: emit nothing more
)

const (
	stObjStart     = iota // after '{': expecting a key or '}'
	stKeyStart            // after ',': expecting a key
	stKey                 // inside a key string
	stColon               // expecting ':'
	stValue               // expecting a value
	stReplyStr            // inside the replyText string value
	stReplyEsc            // after '\' inside replyText
	stReplyHex            // inside \uXXXX inside replyText
	stReplyPairBS         // after a high surrogate: expecting '\'
	stReplyPairU          // expecting 'u' of the low surrogate escape
	stReplyPairHex        // inside the low surrogate \uXXXX
	stSkip                // inside a value that is not replyText (string or nested)
	stLit                 // inside a number, true, false or null
	stAfterValue          // after a value: expecting ',' or '}'
)

// replyTextExtractor incrementally decodes the top-level "replyText" string of the
// model's JSON reply. Other fields are skipped. Output is always complete UTF-8,
// even when chunks split a multi-byte rune or a JSON escape.
type replyTextExtractor struct {
	mode  int
	st    int
	head  []byte // lead bytes held until the content is known to be JSON or plain
	ticks bool   // a ``` fence was seen in the lead

	key       []byte
	keyEsc    bool
	keyLong   bool
	isReply   bool // the current key is "replyText" and it has not been seen yet
	replySeen bool

	nest  int // skip depth for objects and arrays
	inStr bool
	esc   bool

	hexN  int
	hexV  rune
	hi    rune
	hasHi bool
	pend  []byte // incomplete UTF-8 bytes of the reply text
	out   []byte
}

func newReplyTextExtractor() *replyTextExtractor {
	return &replyTextExtractor{mode: modeLead}
}

// Feed consumes the next part of the joined content and returns the newly decoded text.
func (x *replyTextExtractor) Feed(p []byte) string {
	for _, c := range p {
		for !x.step(c) {
		}
	}
	return x.take()
}

// Finish flushes any held bytes at the end of the content.
func (x *replyTextExtractor) Finish() string {
	if x.mode == modeLead {
		x.toPlain()
	}
	x.flushPend()
	return x.take()
}

func (x *replyTextExtractor) take() string {
	s := string(x.out)
	x.out = x.out[:0]
	return s
}

// step consumes c and reports whether it was used; false means reprocess c in the new state.
func (x *replyTextExtractor) step(c byte) bool {
	switch x.mode {
	case modeLead:
		return x.stepLead(c)
	case modePlain:
		x.raw(c)
		return true
	case modeJSON:
		return x.stepJSON(c)
	}
	return true
}

func (x *replyTextExtractor) stepLead(c byte) bool {
	switch {
	case isSpace(c):
		x.head = append(x.head, c)
	case c == '`':
		x.ticks = true
		x.head = append(x.head, c)
	case c == '{':
		x.mode = modeJSON
		x.st = stObjStart
		x.head = nil
	case x.ticks && isASCIILetter(c):
		x.head = append(x.head, c)
	default:
		x.toPlain()
		return false
	}
	return true
}

// toPlain switches to plain text and passes the held lead bytes through unchanged.
func (x *replyTextExtractor) toPlain() {
	x.mode = modePlain
	for _, c := range x.head {
		x.raw(c)
	}
	x.head = nil
}

func (x *replyTextExtractor) fail() bool {
	x.mode = modeDone
	return true
}

func (x *replyTextExtractor) stepJSON(c byte) bool {
	switch x.st {
	case stObjStart:
		switch {
		case isSpace(c):
		case c == '"':
			x.beginKey()
		case c == '}':
			x.mode = modeDone
		default:
			return x.fail()
		}
	case stKeyStart:
		switch {
		case isSpace(c):
		case c == '"':
			x.beginKey()
		default:
			return x.fail()
		}
	case stKey:
		switch {
		case x.keyEsc:
			x.keyEsc = false
			x.addKeyByte(c)
		case c == '\\':
			x.keyEsc = true
			x.addKeyByte(c)
		case c == '"':
			x.isReply = !x.keyLong && !x.replySeen && decodesToReplyText(x.key)
			x.st = stColon
		default:
			x.addKeyByte(c)
		}
	case stColon:
		switch {
		case isSpace(c):
		case c == ':':
			x.st = stValue
		default:
			return x.fail()
		}
	case stValue:
		isReply := x.isReply
		x.isReply = false
		switch {
		case isSpace(c):
			x.isReply = isReply
		case c == '"' && isReply:
			x.replySeen = true
			x.st = stReplyStr
		case c == '"':
			x.st, x.inStr, x.nest = stSkip, true, 0
		case c == '{' || c == '[':
			x.st, x.inStr, x.nest = stSkip, false, 1
		default:
			x.st = stLit
			return false
		}
	case stReplyStr:
		switch c {
		case '"':
			x.flushPend()
			x.st = stAfterValue
		case '\\':
			x.st = stReplyEsc
		default:
			x.raw(c)
		}
	case stReplyEsc:
		return x.replyEscape(c)
	case stReplyHex:
		d := hexDigit(c)
		if d < 0 {
			return x.fail()
		}
		x.hexV = x.hexV*16 + rune(d)
		if x.hexN++; x.hexN == 4 {
			x.st = stReplyStr
			x.codeUnit(x.hexV)
		}
	case stReplyPairBS:
		if c == '\\' {
			x.st = stReplyPairU
			return true
		}
		x.st = stReplyStr
		x.emitPairFailure()
		return false
	case stReplyPairU:
		if c == 'u' {
			x.st, x.hexN, x.hexV = stReplyPairHex, 0, 0
			return true
		}
		// The lone high surrogate is invalid. The backslash starts a new escape.
		x.emitPairFailure()
		x.st = stReplyEsc
		return false
	case stReplyPairHex:
		d := hexDigit(c)
		if d < 0 {
			return x.fail()
		}
		x.hexV = x.hexV*16 + rune(d)
		if x.hexN++; x.hexN == 4 {
			lo := x.hexV
			x.st = stReplyStr
			if lo >= 0xDC00 && lo < 0xE000 {
				hi := x.hi
				x.hasHi = false
				x.emit(0x10000 + (hi-0xD800)<<10 + (lo - 0xDC00))
			} else {
				x.emitPairFailure()
				x.codeUnit(lo)
			}
		}
	case stSkip:
		x.skip(c)
	case stLit:
		switch c {
		case ' ', '\t', '\r', '\n', ',', '}', ']':
			x.st = stAfterValue
			return false
		}
	case stAfterValue:
		switch {
		case isSpace(c):
		case c == ',':
			x.st = stKeyStart
		case c == '}':
			x.mode = modeDone
		default:
			return x.fail()
		}
	}
	return true
}

func (x *replyTextExtractor) beginKey() {
	x.st = stKey
	x.key = x.key[:0]
	x.keyEsc = false
	x.keyLong = false
}

func (x *replyTextExtractor) addKeyByte(c byte) {
	if len(x.key) < maxKeyBytes {
		x.key = append(x.key, c)
	} else {
		x.keyLong = true
	}
}

// replyEscape handles the byte after a backslash inside replyText.
func (x *replyTextExtractor) replyEscape(c byte) bool {
	x.st = stReplyStr
	switch c {
	case '"', '\\', '/':
		x.emit(rune(c))
	case 'b':
		x.emit('\b')
	case 'f':
		x.emit('\f')
	case 'n':
		x.emit('\n')
	case 'r':
		x.emit('\r')
	case 't':
		x.emit('\t')
	case 'u':
		x.st, x.hexN, x.hexV = stReplyHex, 0, 0
	default:
		return x.fail()
	}
	return true
}

// codeUnit handles a complete \uXXXX value that is not the low half of a pair.
func (x *replyTextExtractor) codeUnit(r rune) {
	switch {
	case r >= 0xD800 && r < 0xDC00:
		x.hi, x.hasHi = r, true
		x.st = stReplyPairBS
	case r >= 0xDC00 && r < 0xE000:
		x.emit(utf8.RuneError)
	default:
		x.emit(r)
	}
}

// emitPairFailure emits U+FFFD for a high surrogate that was not followed by its low half.
func (x *replyTextExtractor) emitPairFailure() {
	if x.hasHi {
		x.hasHi = false
		x.emit(utf8.RuneError)
	}
}

// skip consumes a value that is not replyText, tracking strings and nesting.
func (x *replyTextExtractor) skip(c byte) {
	if x.inStr {
		switch {
		case x.esc:
			x.esc = false
		case c == '\\':
			x.esc = true
		case c == '"':
			x.inStr = false
			if x.nest == 0 {
				x.st = stAfterValue
			}
		}
		return
	}
	switch c {
	case '"':
		x.inStr = true
	case '{', '[':
		x.nest++
	case '}', ']':
		if x.nest--; x.nest == 0 {
			x.st = stAfterValue
		}
	}
}

// raw appends one byte of text, holding back incomplete UTF-8 sequences.
func (x *replyTextExtractor) raw(c byte) {
	x.pend = append(x.pend, c)
	for len(x.pend) > 0 && utf8.FullRune(x.pend) {
		r, n := utf8.DecodeRune(x.pend)
		x.out = utf8.AppendRune(x.out, r)
		x.pend = x.pend[n:]
	}
}

// flushPend emits held bytes that can no longer complete a rune.
func (x *replyTextExtractor) flushPend() {
	for len(x.pend) > 0 {
		r, n := utf8.DecodeRune(x.pend)
		x.out = utf8.AppendRune(x.out, r)
		x.pend = x.pend[n:]
	}
}

func (x *replyTextExtractor) emit(r rune) {
	x.flushPend()
	x.out = utf8.AppendRune(x.out, r)
}

func decodesToReplyText(raw []byte) bool {
	var k string
	return json.Unmarshal(append(append([]byte{'"'}, raw...), '"'), &k) == nil && k == "replyText"
}

func hexDigit(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
