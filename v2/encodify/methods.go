package encodify

import (
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// Method is a way of writing a frame as text.
type Method string

// Lang is the script of the output.
type Lang string

const (
	MethodMini     Method = "mini"     // Base62 code inside a short sentence (built-in, or the carrier)
	MethodLetters  Method = "letters"  // Persian letters (fa), base64url (en), Cyrillic letters (ru), Chinese characters (zh)
	MethodCompact  Method = "compact"  // 4096-word list, 12 bits per word
	MethodSentence Method = "sentence" // the same words set in sentence templates
	MethodStealth  Method = "stealth"  // look-alike letters inside a cover text
	MethodZWC      Method = "zwc"      // invisible characters inside a cover text

	LangFa Lang = "fa"
	LangEn Lang = "en"
	LangRu Lang = "ru"
	LangZh Lang = "zh" // Simplified Chinese

	// DefaultMethod is the densest method that stays Persian text.
	DefaultMethod = MethodLetters
)

// Langs lists every language in the order they are offered.
var Langs = []Lang{LangFa, LangEn, LangRu, LangZh}

// Methods lists every method in the order they are offered.
var Methods = []Method{MethodLetters, MethodMini, MethodCompact, MethodSentence, MethodStealth, MethodZWC, MethodCompressed}

type candidate struct {
	frame  []byte
	lang   Lang
	method Method // set when the decoder tells two methods apart (compact or sentence)
	erased []int  // frame bytes known to be unreadable (an unknown word or letter), for recovery
}

type method struct {
	name   Method
	encode func(frame []byte, lang Lang, carrier string) (string, error)
	decode func(text string) []candidate
}

// methods is the decode order: the most specific shapes first.
var methods = []method{
	{MethodZWC, encodeZWC, decodeZWC},
	{MethodMini, encodeMini, decodeMini},
	{MethodLetters, encodeLetters, decodeLetters},
	{MethodCompact, encodeCompact, decodeWords},
	{MethodStealth, encodeStealth, decodeStealth},
}

func methodOf(name Method) (method, error) {
	if name == "" {
		name = DefaultMethod
	}
	if name == MethodSentence {
		return method{MethodSentence, encodeSentence, decodeWords}, nil
	}
	for _, m := range methods {
		if m.name == name {
			return m, nil
		}
	}
	return method{}, errors.New("encodify: unknown method " + string(name))
}

// Word tables: 4096 frequent short words of each language, from
// github.com/hermitdave/FrequencyWords (MIT), without the filler words of the sentence templates.
// Persian, English and Russian words have 2-7 letters; Russian ones are lowercase and have no ё.
// Chinese words are all exactly two characters and hold none of the Chinese filler characters,
// because Chinese text has no spaces: see decodeZhWords.
// Religious, political, military, violent, crude and similar words are left out or replaced by
// everyday ones, so the text does not catch a filter's or a reader's eye.
//
// letters_zh.txt is the Chinese letters alphabet: the 4096 most frequent Simplified characters
// (GB 2312) of the same source, without the ones that carry such a meaning.
var (
	//go:embed words_fa.txt
	wordsFaRaw string
	//go:embed words_en.txt
	wordsEnRaw string
	//go:embed words_ru.txt
	wordsRuRaw string
	//go:embed words_zh.txt
	wordsZhRaw string
	//go:embed letters_zh.txt
	lettersZhRaw string

	// The tables take 2 MB, of the 50 iOS gives the VPN process, which seldom needs them: each is
	// made when it is first used.
	wordTable = map[Lang]func() []string{
		LangFa: lazyWords(&wordsFaRaw), LangEn: lazyWords(&wordsEnRaw),
		LangRu: lazyWords(&wordsRuRaw), LangZh: lazyWords(&wordsZhRaw),
	}
	wordIndex = map[Lang]func() map[string]int{
		LangFa: lazyIndex(LangFa), LangEn: lazyIndex(LangEn),
		LangRu: lazyIndex(LangRu), LangZh: lazyIndex(LangZh),
	}
	faLetters         = []rune("ابپتثجچحخدذرزژسشصضطظعغفقکگلمنوهیآء۰۱۲۳۴۵۶۷۸۹")
	faLetterIndex     = runeIndex(faLetters)
	persianNormalizer = strings.NewReplacer("ي", "ی", "ك", "ک", "ى", "ی", "ە", "ه", "ۆ", "و")
	// ruLetters is the Russian alphabet without ё, lowercase then uppercase: 64 letters, 6 bits each.
	ruLetters     = []rune("абвгдежзийклмнопрстуфхцчшщъыьэюяАБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ")
	ruLetterIndex = runeIndex(ruLetters)
	// ruLetterNormalizer reads ё as е, and a Latin letter typed for the Cyrillic one it looks like.
	ruLetterNormalizer = strings.NewReplacer("ё", "е", "Ё", "Е",
		"a", "а", "c", "с", "e", "е", "o", "о", "p", "р", "x", "х", "y", "у",
		"A", "А", "B", "В", "C", "С", "E", "Е", "H", "Н", "K", "К", "M", "М", "O", "О", "P", "Р", "T", "Т", "X", "Х")
	// zhLetters is the Chinese letters alphabet: 4096 characters, 12 bits each.
	zhLetters     = sync.OnceValue(func() []rune { return []rune(stripSpace(lettersZhRaw)) })
	zhLetterIndex = sync.OnceValue(func() map[rune]int {
		index := runeIndex(zhLetters())
		if len(index) != 4096 {
			panic("encodify: the Chinese letter alphabet must have 4096 letters")
		}
		return index
	})
	enLettersPrefix     = "enc1:" // still read: earlier English letters text had it
	sentencePunctuation = "،,.!?؟;:؛"
	sentenceFillers     = map[Lang][]string{
		LangFa: {"و", "با", "از", "تا", "یا", "برای"},
		LangEn: {"and", "with", "from", "to", "or", "for"},
		LangRu: {"и", "с", "от", "до", "или", "для"},
		LangZh: {"和", "跟", "从", "到", "或", "与"}, // one character each: no table word holds one
	}
	sentenceFillerLookup = map[string]bool{}
	zhFillerRunes        = map[rune]bool{}
)

func init() {
	if len(ruLetters) != 64 {
		panic("encodify: the Russian letter alphabet must have 64 letters")
	}
	for _, l := range sentenceFillers {
		for _, w := range l {
			sentenceFillerLookup[w] = true
		}
	}
	for _, w := range sentenceFillers[LangZh] {
		zhFillerRunes[[]rune(w)[0]] = true
	}
}

func lazyWords(raw *string) func() []string {
	return sync.OnceValue(func() []string {
		words := strings.Fields(*raw)
		if len(words) != 4096 {
			panic("encodify: word tables must have 4096 words")
		}
		return words
	})
}

func lazyIndex(lang Lang) func() map[string]int {
	return sync.OnceValue(func() map[string]int { return indexOf(wordTable[lang]()) })
}

func indexOf(words []string) map[string]int {
	m := make(map[string]int, len(words))
	for i, w := range words {
		m[w] = i
	}
	return m
}

func runeIndex(rs []rune) map[rune]int {
	m := make(map[rune]int, len(rs))
	for i, r := range rs {
		m[r] = i
	}
	return m
}

// ---- bit helpers ----

// toSymbols splits data into big-endian groups of bits; the last group is zero padded.
func toSymbols(data []byte, bits uint) []int {
	out := make([]int, 0, (len(data)*8+int(bits)-1)/int(bits))
	acc, n := 0, uint(0)
	for _, b := range data {
		acc = acc<<8 | int(b)
		n += 8
		for n >= bits {
			n -= bits
			out = append(out, (acc>>n)&(1<<bits-1))
		}
		acc &= 1<<n - 1
	}
	if n > 0 {
		out = append(out, (acc<<(bits-n))&(1<<bits-1))
	}
	return out
}

func fromSymbols(syms []int, bits uint) []byte {
	out := make([]byte, 0, len(syms)*int(bits)/8)
	acc, n := 0, uint(0)
	for _, s := range syms {
		acc = acc<<bits | s
		n += bits
		for n >= 8 {
			n -= 8
			out = append(out, byte(acc>>n))
		}
		acc &= 1<<n - 1
	}
	return out
}

// ---- letters ----

func encodeLetters(frame []byte, lang Lang, _ string) (string, error) {
	switch lang {
	case LangEn:
		// no prefix: the frame check alone tells it apart from other text, and a prefix would
		// mark the text as what it is
		return base64.RawURLEncoding.EncodeToString(frame), nil
	case LangRu:
		return symbolLetters(frame, 6, ruLetters), nil
	case LangZh:
		return symbolLetters(frame, 12, zhLetters()), nil
	}
	return string(toLetterGroups(frame)), nil
}

// symbolLetters writes each group of bits as one letter of a power-of-two alphabet: 6 bits a
// Russian letter, 12 bits a Chinese character. Being bit-aligned, a wrong letter spoils at most
// the 2 bytes its bits lie in, which recovery repairs.
func symbolLetters(frame []byte, bits uint, alphabet []rune) string {
	syms := toSymbols(frame, bits)
	out := make([]rune, len(syms))
	for i, s := range syms {
		out[i] = alphabet[s]
	}
	return string(out)
}

func decodeLetters(text string) []candidate {
	t := strings.TrimSpace(text)
	if en := strings.TrimPrefix(t, enLettersPrefix); en != t || base64URLText.MatchString(en) {
		data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(stripSpace(en), "="))
		if err != nil {
			return nil
		}
		return []candidate{{data, LangEn, "", nil}}
	}
	t = stripSpace(t)
	switch scriptLang(t, false) { // the script tells the alphabet: only one is tried
	case LangRu:
		return decodeSymbolLetters([]rune(ruLetterNormalizer.Replace(t)), 6, ruLetterIndex, LangRu)
	case LangZh:
		return decodeSymbolLetters([]rune(t), 12, zhLetterIndex(), LangZh)
	}
	t = persianNormalizer.Replace(t)
	if len([]rune(t)) < 6 {
		return nil
	}
	data, erased, ok := fromLetterGroups([]rune(t))
	if !ok {
		return nil
	}
	return []candidate{{data, LangFa, "", erased}}
}

// decodeSymbolLetters reads symbolLetters text. A letter outside the alphabet marks the bytes its
// bits lie in as erased; more than one such letter in 10 is not this method.
func decodeSymbolLetters(rs []rune, bits uint, index map[rune]int, lang Lang) []candidate {
	if len(rs)*int(bits) < minFrameLen*8 {
		return nil
	}
	syms := make([]int, len(rs))
	var unknown []int
	for i, r := range rs {
		s, ok := index[r]
		if !ok {
			unknown = append(unknown, i)
		}
		syms[i] = s
	}
	if len(unknown)*10 > len(rs) {
		return nil
	}
	return appendSymbolCandidates(nil, syms, unknown, bits, lang, "")
}

// Persian letters write each 2 bytes as 3 letters of the 44-letter alphabet (44^3 > 65536) and a
// last odd byte as 2 letters. Groups keep a wrong letter from spoiling more than its 2 bytes, so
// recovery can repair it; a big number in base 44 would spread it over the whole text.
func toLetterGroups(data []byte) []rune {
	base := len(faLetters)
	out := make([]rune, 0, (len(data)*3+1)/2)
	for i := 0; i < len(data); i += 2 {
		if i+1 == len(data) {
			v := int(data[i])
			out = append(out, faLetters[v/base], faLetters[v%base])
			break
		}
		v := int(data[i])<<8 | int(data[i+1])
		out = append(out, faLetters[v/(base*base)], faLetters[v/base%base], faLetters[v%base])
	}
	return out
}

// fromLetterGroups reads toLetterGroups text. A letter outside the alphabet, or a group that
// is out of range, marks its bytes as erased; more than one such group in 20 is not this method.
func fromLetterGroups(rs []rune) ([]byte, []int, bool) {
	base := len(faLetters)
	if len(rs)%3 == 1 {
		return nil, nil, false
	}
	data := make([]byte, 0, len(rs)*2/3+1)
	var erased []int
	for i := 0; i < len(rs); i += 3 {
		n := min(3, len(rs)-i)
		v, bad := 0, false
		for _, r := range rs[i : i+n] {
			d, ok := faLetterIndex[r]
			if !ok {
				bad = true
			}
			v = v*base + d
		}
		bytes := 2
		if n == 2 {
			bytes = 1
		}
		if bad || v >= 1<<(8*bytes) {
			for b := 0; b < bytes; b++ {
				erased = append(erased, len(data)+b)
			}
			v = 0
		}
		if bytes == 2 {
			data = append(data, byte(v>>8), byte(v))
		} else {
			data = append(data, byte(v))
		}
	}
	if len(data) < minFrameLen || len(erased)*10 > len(data) {
		return nil, nil, false
	}
	return data, erased, true
}

// base64URLText is English letters text: base64url only, at least a frame long.
var base64URLText = regexp.MustCompile(`^[A-Za-z0-9_-]{6,}$`)

func stripSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '\u200c' {
			return -1
		}
		return r
	}, s)
}

// ---- mini ----

const base62Alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

var (
	miniTemplates = map[Lang][]string{
		LangFa: {"این {} رو یادت نره", "شماره سفارش {} رو بگیر", "این {} رو چک کن", "برات فرستادم {} نگاش کن", "سلام! ببین {} چیه"},
		LangEn: {"Your order number is {}", "Use reference {} at pickup", "Here is the booking {}", "Check this {} please", "Hi! See {} here"},
		LangRu: {"Ваш заказ {} готов к выдаче", "Номер брони {} на субботу", "Посылка {} уже в пути", "Билеты по номеру {} оплачены", "Привет! Квитанция {} у меня"},
		LangZh: {"您的订单{}已发货", "取件号{}，请到前台领取", "预订单号{}，周六见", "快递单号{}，明天送到", "你好！票号{}，记得带上"},
	}
	base62Token = regexp.MustCompile(`[0-9A-Za-z]{6,}`)
)

// encodeMini puts the code in carrier when it is given: in place of its first "{}", or after it
// when it has none. Otherwise one of the built-in sentences is used.
func encodeMini(frame []byte, lang Lang, carrier string) (string, error) {
	if len(frame) > miniMaxCode*5/8 { // a letter holds a little under 6 bits, and more than 5
		return "", errMiniTooLong
	}
	n := new(big.Int).SetBytes(append([]byte{1}, frame...)) // the leading 1 keeps leading zero bytes
	code := n.Text(62)                                      // big uses 0-9a-zA-Z; remap to our alphabet
	code = remapBase62(code, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", base62Alphabet)
	tpls := miniTemplates[lang]
	tpl := tpls[int(frame[len(frame)-1])%len(tpls)]
	if strings.TrimSpace(carrier) != "" {
		tpl = carrier
		if !strings.Contains(tpl, "{}") {
			tpl = strings.TrimRightFunc(tpl, unicode.IsSpace) + " {}"
		}
	}
	before, after, _ := strings.Cut(tpl, "{}")
	// a letter or digit touching the code would be read as part of it
	if r := []rune(before); len(r) > 0 && isBase62(r[len(r)-1]) {
		before += " "
	}
	if r := []rune(after); len(r) > 0 && isBase62(r[0]) {
		after = " " + after
	}
	return before + code + after, nil
}

func isBase62(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// miniMaxTokens bounds the tokens decodeMini tries. The words of the text around the code look
// like codes too when they have 6 Latin letters or more, so every token is tried, the longest
// first: the frame check and recovery reject the ones that are not the code.
const miniMaxTokens = 16

// miniMaxCode bounds the length of a code. Reading one takes time that grows with the square of its
// length, and the base64 of a large subscription is one long token: 3 MB of it took over 2 minutes.
const miniMaxCode = 1 << 16

var errMiniTooLong = errors.New("encodify: too long for the mini method; use another method")

func remapBase62(s, from, to string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		sb.WriteByte(to[strings.IndexByte(from, s[i])])
	}
	return sb.String()
}

func decodeMini(text string) []candidate {
	var out []candidate
	lang := scriptLang(text, false)
	tokens := base62Token.FindAllString(text, -1)
	sort.SliceStable(tokens, func(i, j int) bool { return len(tokens[i]) > len(tokens[j]) })
	if len(tokens) > miniMaxTokens {
		tokens = tokens[:miniMaxTokens]
	}
	for _, tok := range tokens {
		if len(tok) > miniMaxCode {
			continue
		}
		n, ok := new(big.Int).SetString(remapBase62(tok, base62Alphabet, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"), 62)
		if !ok {
			continue
		}
		b := n.Bytes()
		if len(b) < 1+minFrameLen || b[0] != 1 {
			continue
		}
		out = append(out, candidate{b[1:], lang, "", nil})
	}
	return out
}

// scriptLang is the language whose script most letters of s are in: Arabic script is Persian,
// Cyrillic is Russian, Chinese characters are Chinese. Latin letters are English; they count only
// when latin is set (a Base62 code or an invisible payload sits in text of any language), and a
// text with none of these scripts is English.
func scriptLang(s string, latin bool) Lang {
	var fa, en, ru, zh int
	for _, r := range s {
		switch {
		case r >= 0x0600 && r <= 0x06FF:
			fa++
		case r >= 0x0400 && r <= 0x04FF:
			ru++
		case r >= 0x4E00 && r <= 0x9FFF:
			zh++
		case latin && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'):
			en++
		}
	}
	best, lang := en, LangEn
	for _, c := range []struct {
		n    int
		lang Lang
	}{{fa, LangFa}, {ru, LangRu}, {zh, LangZh}} {
		if c.n > best {
			best, lang = c.n, c.lang
		}
	}
	return lang
}

// ---- compact and sentence (4096 words, 12 bits each) ----

func encodeCompact(frame []byte, lang Lang, _ string) (string, error) {
	if lang == LangZh {
		return strings.Join(frameWords(frame, lang), ""), nil // Chinese has no spaces: see decodeZhWords
	}
	return strings.Join(frameWords(frame, lang), " "), nil
}

var sentenceTemplates = map[Lang][]string{
	LangFa: {"%s و %s با %s", "%s از %s تا %s", "%s یا %s برای %s"},
	LangEn: {"%s and %s with %s", "%s from %s to %s", "%s or %s for %s"},
	LangRu: {"%s и %s с %s", "%s от %s до %s", "%s или %s для %s"},
	LangZh: {"%s和%s跟%s", "%s从%s到%s", "%s或%s与%s"},
}

func encodeSentence(frame []byte, lang Lang, _ string) (string, error) {
	words := frameWords(frame, lang)
	sep, end, space := "، ", ".", " "
	switch lang {
	case LangEn, LangRu:
		sep = ", "
	case LangZh:
		sep, end, space = "，", "。", ""
	}
	var clauses []string
	for i := 0; i < len(words); i += 3 {
		group := words[i:min(i+3, len(words))]
		switch len(group) {
		case 3:
			tpl := sentenceTemplates[lang][(i/3)%len(sentenceTemplates[lang])]
			clauses = append(clauses, fmt.Sprintf(tpl, group[0], group[1], group[2]))
		case 2:
			clauses = append(clauses, group[0]+space+sentenceFillers[lang][0]+space+group[1])
		default:
			clauses = append(clauses, group[0])
		}
	}
	s := strings.Join(clauses, sep) + end
	if lang == LangEn || lang == LangRu {
		rs := []rune(s)
		rs[0] = unicode.ToUpper(rs[0])
		s = string(rs)
	}
	return s, nil
}

func frameWords(frame []byte, lang Lang) []string {
	table := wordTable[lang]()
	syms := toSymbols(frame, 12)
	out := make([]string, len(syms))
	for i, s := range syms {
		out[i] = table[s]
	}
	return out
}

func decodeWords(text string) []candidate {
	t := strings.Map(func(r rune) rune {
		if strings.ContainsRune(sentencePunctuation, r) {
			return ' '
		}
		return r
	}, text)
	out := decodeZhWords(text)
	tokens := strings.Fields(t)
	if len(tokens) < 2 {
		return out
	}
	for _, lang := range []Lang{LangFa, LangEn, LangRu} {
		idx := wordIndex[lang]()
		// known: the words of the table, an unknown word left out (a word added to the text).
		// held: an unknown word kept in its place as erased (a word mistyped or autocorrected).
		var known, held, unknownAt []int
		fillers := 0
		for _, tok := range tokens {
			switch lang {
			case LangFa:
				tok = persianNormalizer.Replace(tok)
			case LangRu:
				tok = strings.ReplaceAll(strings.ToLower(tok), "ё", "е")
			default:
				tok = strings.ToLower(tok)
			}
			if sentenceFillerLookup[tok] {
				fillers++
				continue
			}
			if i, ok := idx[tok]; ok {
				known = append(known, i)
				held = append(held, i)
			} else {
				unknownAt = append(unknownAt, len(held))
				held = append(held, 0)
			}
		}
		if len(known) < 2 || len(unknownAt)*10 > len(known) {
			continue
		}
		m := MethodCompact
		if fillers > 0 {
			m = MethodSentence
		}
		out = appendSymbolCandidates(out, known, nil, 12, lang, m)
		if len(unknownAt) > 0 {
			out = appendSymbolCandidates(out, held, unknownAt, 12, lang, m)
		}
	}
	return out
}

// decodeZhWords reads Chinese compact and sentence text. Chinese is written without spaces, so
// the words cannot be split at them. Instead every table word is exactly two characters and none
// holds a filler character (和 跟 从 到 或 与): the Chinese characters of the text, the fillers
// left out, are the words two by two. Anything else (punctuation, spaces, Latin letters, digits)
// is skipped. Compact text is the bare words; a filler marks sentence text.
func decodeZhWords(text string) []candidate {
	var rs []rune
	fillers := 0
	for _, r := range text {
		switch {
		case r < 0x4E00 || r > 0x9FFF:
		case zhFillerRunes[r]:
			fillers++
		default:
			rs = append(rs, r)
		}
	}
	if len(rs) < 4 || len(rs)%2 != 0 {
		return nil
	}
	idx := wordIndex[LangZh]()
	var known, held, unknownAt []int // as in decodeWords
	for i := 0; i < len(rs); i += 2 {
		if w, ok := idx[string(rs[i:i+2])]; ok {
			known = append(known, w)
			held = append(held, w)
		} else {
			unknownAt = append(unknownAt, len(held))
			held = append(held, 0)
		}
	}
	if len(known) < 2 || len(unknownAt)*10 > len(known) {
		return nil
	}
	m := MethodCompact
	if fillers > 0 {
		m = MethodSentence
	}
	out := appendSymbolCandidates(nil, known, nil, 12, LangZh, m)
	if len(unknownAt) > 0 {
		out = appendSymbolCandidates(out, held, unknownAt, 12, LangZh, m)
	}
	return out
}

// appendSymbolCandidates adds the frame that syms (words or letters of bits bits each) give, the
// bytes of the symbols at erasedSyms marked erased.
func appendSymbolCandidates(out []candidate, syms, erasedSyms []int, bits uint, lang Lang, m Method) []candidate {
	data := fromSymbols(syms, bits)
	var erased []int
	n := int(bits)
	for _, w := range erasedSyms {
		for b := w * n / 8; b <= (w*n+n-1)/8 && b < len(data); b++ {
			if len(erased) == 0 || erased[len(erased)-1] != b { // two symbols can share a byte
				erased = append(erased, b)
			}
		}
	}
	out = append(out, candidate{data, lang, m, erased})
	if bits < 8 {
		return out // the padding is shorter than a byte
	}
	// 12-bit symbols can end with a whole padding byte: also try without it.
	if len(data) > 0 && data[len(data)-1] == 0 {
		var trimmed []int
		for _, e := range erased {
			if e < len(data)-1 {
				trimmed = append(trimmed, e)
			}
		}
		out = append(out, candidate{data[:len(data)-1], lang, m, trimmed})
	}
	return out
}

// ---- stealth (look-alike letters) ----

// stealthPairs: writing the second rune of a pair instead of the first is a 1 bit.
var stealthPairs = map[Lang][][2]rune{
	LangFa: {{'ک', 'ك'}, {'ی', 'ي'}, {'ه', 'ە'}, {'و', 'ۆ'}},
	LangEn: {{'a', 'а'}, {'e', 'е'}, {'o', 'о'}, {'c', 'с'}, {'p', 'р'}, {'x', 'х'}, {'y', 'у'}, {'i', 'і'}},
	// Russian: the Latin letter that looks like the Cyrillic one, the reverse of English.
	LangRu: {{'а', 'a'}, {'е', 'e'}, {'о', 'o'}, {'с', 'c'}, {'р', 'p'}, {'х', 'x'}, {'у', 'y'}},
	// Chinese has no look-alike letters; what does vary in everyday typing is the width of
	// punctuation and digits: a half-width mark for a full-width one, a full-width digit for a
	// half-width one.
	LangZh: {
		{'，', ','}, {'。', '.'}, {'：', ':'}, {'；', ';'}, {'！', '!'}, {'？', '?'}, {'（', '('}, {'）', ')'},
		{'0', '０'}, {'1', '１'}, {'2', '２'}, {'3', '３'}, {'4', '４'}, {'5', '５'}, {'6', '６'}, {'7', '７'}, {'8', '８'}, {'9', '９'},
	},
}

var stealthCarriers = map[Lang][]string{
	LangFa: {
		"سلام، امیدوارم حالت خوب باشه. دیروز با بچه‌ها رفتیم کوه و خیلی خوش گذشت.",
		"یکی از دوستام گفت این هفته هوا سرد میشه، کاپشن یادت نره.",
		"کتابی که گفته بودی رو خریدم، هنوز وقت نکردم بخونمش ولی تعریفش رو زیاد شنیدم.",
		"فردا صبح زود کلاس دارم، اگه وقت کردی یه زنگ بهم بزن که هماهنگ کنیم.",
		"مامانم کیک پخته و میگه حتما بیای خونه‌مون، همه منتظرت هستیم.",
		"این روزها کار خیلی زیاده و وقت ندارم، ولی هر وقت بیکار شدم خبرت می‌کنم.",
	},
	LangEn: {
		"Hey, hope you are doing well. We went hiking yesterday and it was a lovely day.",
		"A friend of mine says it is going to get cold this week, so pack a warm coat.",
		"I bought the book you recommended; I have not opened it yet, but people love it.",
		"I have an early class tomorrow morning, so call me when you can and we can plan.",
		"Mom baked a cake and says you should come over, everyone is excited to see you.",
		"Work has been crazy these days, but once things calm down I will let you know.",
	},
	LangRu: {
		"Привет, надеюсь, у тебя все хорошо. Вчера мы с ребятами ходили в горы, погода была отличная.",
		"Подруга говорит, что на этой неделе похолодает, так что не забудь теплую куртку.",
		"Купил книгу, которую ты советовал, пока не открывал, но все ее очень хвалят.",
		"Завтра с утра у меня занятия, позвони, когда освободишься, и обо всем договоримся.",
		"Мама испекла пирог и просит, чтобы ты обязательно зашел, все тебя очень ждут.",
		"На работе сейчас много дел, но как только станет спокойнее, я сразу тебе напишу.",
	},
	LangZh: {
		"你好，最近怎么样？昨天我们8个人去爬山，天气很好，风景也很美。",
		"朋友说，这周会降温，早上只有5度；出门的时候，记得多穿一件外套！",
		"你推荐的那本书，我买了，一共320页；还没开始看，不过大家都说很好。",
		"明天早上9点我有课，下午3点以后有空；你方便的时候，给我打个电话吧。",
		"妈妈做了蛋糕，还准备了6个菜，让你周末一定来家里吃饭，大家都在等你！",
		"这几天工作比较忙，每天要到7点才下班；等有空了，我马上告诉你，好吗？",
	},
}

func stealthLookup(lang Lang) (zero, one map[rune]rune) {
	zero, one = map[rune]rune{}, map[rune]rune{}
	for _, p := range stealthPairs[lang] {
		zero[p[0]] = p[1]
		one[p[1]] = p[0]
	}
	return
}

func encodeStealth(frame []byte, lang Lang, carrier string) (string, error) {
	payload := binary.AppendUvarint(nil, uint64(len(frame)))
	payload = append(payload, frame...)
	bits := toSymbols(payload, 1)
	zero, one := stealthLookup(lang)
	// A carrier must not already contain 1-bit letters, or they would be read as data.
	var src []rune
	for _, r := range carrier {
		if b, ok := one[r]; ok {
			r = b
		}
		src = append(src, r)
	}
	var out []rune
	bi, ci := 0, 0
	for bi < len(bits) {
		if len(src) == 0 {
			src = []rune(stealthCarriers[lang][ci%len(stealthCarriers[lang])])
			if len(out) > 0 {
				out = append(out, ' ')
			}
			ci++
		}
		r := src[0]
		src = src[1:]
		if alt, ok := zero[r]; ok {
			if bits[bi] == 1 {
				r = alt
			}
			bi++
		}
		out = append(out, r)
	}
	out = append(out, src...)
	return string(out), nil
}

func decodeStealth(text string) []candidate {
	var out []candidate
	// the language of the cover text first: an English and a Russian text share their letters
	langs := []Lang{scriptLang(text, true)}
	for _, lang := range Langs {
		if lang != langs[0] {
			langs = append(langs, lang)
		}
	}
	for _, lang := range langs {
		zero, one := stealthLookup(lang)
		var bits []int
		ones := 0
		for _, r := range text {
			if _, ok := zero[r]; ok {
				bits = append(bits, 0)
			} else if _, ok := one[r]; ok {
				bits = append(bits, 1)
				ones++
			}
		}
		if ones == 0 {
			continue
		}
		data := fromSymbols(bits, 1)
		n, k := binary.Uvarint(data)
		if k <= 0 || n < minFrameLen || uint64(len(data)-k) < n {
			continue
		}
		out = append(out, candidate{data[k : k+int(n)], lang, "", nil})
	}
	return out
}

// ---- zwc (invisible characters) ----

var zwcRunes = []rune{'\u200b', '\u200d', '\u2060', '\ufeff'}

var zwcCarriers = map[Lang][]string{
	LangFa: {"سلام، خوبی؟ امروز هوا خیلی خوبه."},
	LangEn: {"Hi, how are you? The weather is lovely today."},
	LangRu: {
		"Привет, как дела? Сегодня на улице отличная погода.",
		"Доброе утро! Не забудь взять зонт, обещают дождь.",
		"Спасибо за вчерашний ужин, все было очень вкусно.",
		"Мы уже дома, доехали хорошо. Завтра позвоню.",
		"Купи, пожалуйста, хлеб и молоко по дороге домой.",
		"С днем рождения! Желаю счастья и хорошего настроения.",
	},
	LangZh: {
		"你好，最近怎么样？今天天气真不错。",
		"早上好！记得带伞，下午可能会下雨。",
		"谢谢你昨天的晚饭，菜都很好吃。",
		"我们已经到家了，路上很顺利，明天再联系。",
		"回家的路上，麻烦买点面包和牛奶。",
		"生日快乐！祝你每天都有好心情。",
	},
}

func encodeZWC(frame []byte, lang Lang, carrier string) (string, error) {
	if strings.TrimSpace(carrier) == "" {
		carriers := zwcCarriers[lang]
		carrier = carriers[int(frame[len(frame)-1])%len(carriers)]
	}
	var hidden strings.Builder
	for _, s := range toSymbols(frame, 2) {
		hidden.WriteRune(zwcRunes[s])
	}
	rs := []rune(carrier)
	at := len(rs) / 2
	// put it after a space (in Chinese, after a comma or stop inside the text) so words stay whole
	isBreak := func(i int) bool { return rs[i] == ' ' || strings.ContainsRune("，。！？", rs[i]) && i+1 < len(rs) }
	found := false
	for i := at; i < len(rs) && !found; i++ {
		if found = isBreak(i); found {
			at = i + 1
		}
	}
	for i := at - 1; i >= 0 && !found && lang == LangZh; i-- {
		if found = isBreak(i); found {
			at = i + 1
		}
	}
	return string(rs[:at]) + hidden.String() + string(rs[at:]), nil
}

func decodeZWC(text string) []candidate {
	idx := runeIndex(zwcRunes)
	var syms []int
	for i, r := range []rune(text) {
		if r == '\ufeff' && i == 0 { // a byte order mark, not data
			continue
		}
		if s, ok := idx[r]; ok {
			syms = append(syms, s)
		}
	}
	if len(syms) < minFrameLen*4 || len(syms)%4 != 0 {
		return nil
	}
	return []candidate{{fromSymbols(syms, 2), scriptLang(text, false), "", nil}}
}
