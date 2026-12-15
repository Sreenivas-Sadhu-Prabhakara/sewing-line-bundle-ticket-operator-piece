package bundles

import (
	"fmt"
	"strings"
)

// Code 128, Code Set B, written out here with nothing outside the Go standard
// library.
//
// A bundle ticket is scanned a dozen times on its way down a line, and a wrong
// check character does not produce a slightly wrong barcode — it produces one
// a reader rejects, or one it reads as a different ticket, which on this tool
// would mean paying the wrong operator for the wrong bundle. So the encoder is
// written in full rather than approximated.
//
// What is implemented:
//
//   - Code Set B only. A ticket code is letters, digits, hyphen, underscore
//     and full stop (see validCode), all of which are data characters in
//     Set B. There is no Set A, no Set C, no shift and no function character.
//     An all-digit ticket would be about half as wide in Set C; the tool's
//     ticket codes are never all digits, so that compression is not worth the
//     code it would cost.
//   - The symbol character table of 107 patterns, each six element widths
//     (bar, space, bar, space, bar, space) in modules, plus the seven-element
//     stop pattern.
//   - The modulo-103 check character: the start character's value plus each
//     data character's value multiplied by its one-based position.
//   - Quiet zones of ten modules each side, added by the renderer.
//
// WHAT HAS NOT BEEN DONE, stated here, in the README and on the explainer page
// rather than implied away: this encoder has NOT been checked against a
// published set of reference symbols, and it has NOT been tested against a
// physical barcode scanner. No claim of scanner compatibility is made. What it
// has been checked against is in code128_test.go: the structural rules of the
// symbology that hold independently of the table (element counts, module
// widths, even bar-module parity, no two characters sharing a pattern), and a
// decoder that reads every symbol this encoder produces back to the string it
// went in as. Print one ticket and pass it over your own reader before you
// print five hundred.
const (
	// Code128StartB opens a Set B symbol.
	Code128StartB = 104
	// Code128Stop closes every symbol.
	Code128Stop = 106
	// Code128Modulus is the modulus of the check character.
	Code128Modulus = 103
	// Code128QuietModules is the quiet zone each side, in modules. The
	// symbology requires at least ten.
	Code128QuietModules = 10
)

// code128Widths holds the element widths of every Code 128 symbol character,
// indexed by value. Values 0..105 are six elements totalling eleven modules;
// value 106, the stop character, is seven elements totalling thirteen.
// Elements alternate bar, space, bar, space, starting with a bar.
var code128Widths = [107]string{
	"212222", "222122", "222221", "121223", "121322", "131222", "122213", "122312",
	"132212", "221213", "221312", "231212", "112232", "122132", "122231", "113222",
	"123122", "123221", "223211", "221132", "221231", "213212", "223112", "312131",
	"311222", "321122", "321221", "312212", "322112", "322211", "212123", "212321",
	"232121", "111323", "131123", "131321", "112313", "132113", "132311", "211313",
	"231113", "231311", "112133", "112331", "132131", "113123", "113321", "133121",
	"313121", "211331", "231131", "213113", "213311", "213131", "311123", "311321",
	"331121", "312113", "312311", "332111", "314111", "221411", "431111", "111224",
	"111422", "121124", "121421", "141122", "141221", "112214", "112412", "122114",
	"122411", "142112", "142211", "241211", "221114", "413111", "241112", "134111",
	"111242", "121142", "121241", "114212", "124112", "124211", "411212", "421112",
	"421211", "212141", "214121", "412121", "111143", "111341", "131141", "114113",
	"114311", "411113", "411311", "113141", "114131", "311141", "411131",
	"211412",  // 103, start A
	"211214",  // 104, start B
	"211232",  // 105, start C
	"2331112", // 106, stop
}

// Code128SetBValue is the symbol character value of one payload character in
// Set B. Set B carries printable ASCII 32..126 as values 0..94; every value
// above 94 is a shift or function character and is not data, so anything
// outside that range is refused rather than mapped to something.
func Code128SetBValue(r rune) (int, error) {
	if r < 32 || r > 126 {
		return 0, fmt.Errorf("%q cannot go in a Code 128 Set B barcode; only printable ASCII 32 to 126 can", string(r))
	}
	return int(r) - 32, nil
}

// Code128Values turns a payload into its data symbol values, without the
// start, check or stop characters.
func Code128Values(text string) ([]int, error) {
	if text == "" {
		return nil, fmt.Errorf("a barcode needs something to encode; this ticket code is empty")
	}
	out := make([]int, 0, len(text))
	for _, r := range text {
		v, err := Code128SetBValue(r)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Code128Check is the modulo-103 check character for a Set B payload: the
// start character's value, plus each data character's value multiplied by its
// one-based position, taken modulo 103.
//
// This is the character that makes the symbol self-checking, and it is the one
// an encoder is most likely to get wrong.
func Code128Check(text string) (int, error) {
	values, err := Code128Values(text)
	if err != nil {
		return 0, err
	}
	sum := Code128StartB
	for i, v := range values {
		sum += (i + 1) * v
	}
	return sum % Code128Modulus, nil
}

// Code128Symbols is the whole symbol character sequence: start B, the data,
// the check character, stop.
func Code128Symbols(text string) ([]int, error) {
	values, err := Code128Values(text)
	if err != nil {
		return nil, err
	}
	check, err := Code128Check(text)
	if err != nil {
		return nil, err
	}
	out := make([]int, 0, len(values)+3)
	out = append(out, Code128StartB)
	out = append(out, values...)
	out = append(out, check, Code128Stop)
	return out, nil
}

// code128Modules expands one symbol character into modules, "1" for a bar and
// "0" for a space, starting with a bar.
func code128Modules(value int) string {
	widths := code128Widths[value]
	var b strings.Builder
	for i := 0; i < len(widths); i++ {
		module := "0"
		if i%2 == 0 {
			module = "1"
		}
		b.WriteString(strings.Repeat(module, int(widths[i]-'0')))
	}
	return b.String()
}

// Code128Pattern is the whole symbol as a string of modules, from the first
// module of the start character to the last of the stop. Quiet zones are not
// included; the renderer adds them.
func Code128Pattern(text string) (string, error) {
	symbols, err := Code128Symbols(text)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, v := range symbols {
		b.WriteString(code128Modules(v))
	}
	return b.String(), nil
}

// code128ValueOfPattern looks a module pattern back up in the table.
func code128ValueOfPattern(pattern string) (int, bool) {
	for value := range code128Widths {
		if code128Modules(value) == pattern {
			return value, true
		}
	}
	return 0, false
}

// Code128Decode reads a module pattern back to the ticket code it carries, and
// refuses anything that is not a well-formed Set B symbol: a wrong start
// character, an unknown symbol character, a check character that disagrees
// with the data, or a missing stop.
//
// It exists so the encoder is tested against something that reads barcodes
// rather than only against itself.
func Code128Decode(pattern string) (string, error) {
	stop := code128Modules(Code128Stop)
	if !strings.HasSuffix(pattern, stop) {
		return "", fmt.Errorf("this is not a Code 128 symbol: it does not end with the stop character")
	}
	body := strings.TrimSuffix(pattern, stop)
	if len(body)%11 != 0 || len(body) < 22 {
		return "", fmt.Errorf("this is not a Code 128 symbol: %d modules before the stop character is not a whole number of symbol characters", len(body))
	}
	values := make([]int, 0, len(body)/11)
	for i := 0; i < len(body); i += 11 {
		v, ok := code128ValueOfPattern(body[i : i+11])
		if !ok {
			return "", fmt.Errorf("this is not a Code 128 symbol: the bars at module %d match no symbol character", i)
		}
		values = append(values, v)
	}
	if values[0] != Code128StartB {
		return "", fmt.Errorf("this tool reads Code Set B only, and this symbol does not start with the Set B start character")
	}
	data := values[1 : len(values)-1]
	claimed := values[len(values)-1]
	var b strings.Builder
	for _, v := range data {
		if v > 94 {
			return "", fmt.Errorf("this symbol carries a shift or function character, which this tool does not read")
		}
		b.WriteRune(rune(v + 32))
	}
	text := b.String()
	want, err := Code128Check(text)
	if err != nil {
		return "", err
	}
	if claimed != want {
		return "", fmt.Errorf("the check character is %d but the data works out to %d, so this symbol is damaged or was not made by this tool", claimed, want)
	}
	return text, nil
}

// Code128TableSelfCheck verifies the symbol character table against the
// structural rules of Code 128 that hold independently of the table itself: a
// data or start character is six elements and eleven modules, the stop
// character is seven elements and thirteen, every element is one to four
// modules, the bar modules of every character total an even number, and no two
// characters share a pattern.
//
// It runs as a test, and is exported so a unit that wants to satisfy itself
// the table has not been mangled can run it from its own code.
func Code128TableSelfCheck() error {
	seen := make(map[string]int, len(code128Widths))
	for value, widths := range code128Widths {
		wantElements, wantModules := 6, 11
		if value == Code128Stop {
			wantElements, wantModules = 7, 13
		}
		if len(widths) != wantElements {
			return fmt.Errorf("symbol character %d has %d elements, not %d", value, len(widths), wantElements)
		}
		total, bars := 0, 0
		for i := 0; i < len(widths); i++ {
			w := int(widths[i] - '0')
			if w < 1 || w > 4 {
				return fmt.Errorf("symbol character %d has an element %d modules wide; Code 128 elements are one to four", value, w)
			}
			total += w
			if i%2 == 0 {
				bars += w
			}
		}
		if total != wantModules {
			return fmt.Errorf("symbol character %d is %d modules wide, not %d", value, total, wantModules)
		}
		if bars%2 != 0 {
			return fmt.Errorf("symbol character %d has %d bar modules; every Code 128 character has an even number", value, bars)
		}
		pattern := code128Modules(value)
		if other, clash := seen[pattern]; clash {
			return fmt.Errorf("symbol characters %d and %d have the same pattern %s", other, value, pattern)
		}
		seen[pattern] = value
	}
	return nil
}
