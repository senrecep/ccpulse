package config

import (
	"fmt"
	"strconv"
	"strings"
)

var attrs = map[string]string{"bold": "1", "dim": "2", "italic": "3", "underline": "4", "reverse": "7"}

var ansi = map[string]int{"black": 0, "red": 1, "green": 2, "yellow": 3, "blue": 4, "magenta": 5, "cyan": 6, "white": 7}

// badge colors are darker 256-color tones that keep white badge text readable.
var badge = map[string]int{"blue": 25, "purple": 91, "green": 28, "red": 124, "orange": 166, "cyan": 30, "magenta": 127, "yellow": 136, "gray": 240, "grey": 240, "teal": 23}

// SGR turns a color spec such as "bold red", "208", "#ff8800" or "bg:blue white" into SGR
// parameters ("1;31"). With bg every color token is a background.
func SGR(spec string, bg bool) (string, error) {
	var out []string
	for _, tok := range strings.Fields(strings.ToLower(spec)) {
		if a, ok := attrs[tok]; ok {
			out = append(out, a)
			continue
		}
		isBg := bg
		if t, ok := strings.CutPrefix(tok, "bg:"); ok {
			tok, isBg = t, true
		}
		c, err := color(tok, isBg)
		if err != nil {
			return "", err
		}
		out = append(out, c)
	}
	return strings.Join(out, ";"), nil
}

func color(tok string, bg bool) (string, error) {
	base := 30
	if bg {
		base = 40
	}
	if n, ok := ansi[strings.TrimPrefix(tok, "bright_")]; ok {
		if strings.HasPrefix(tok, "bright_") {
			return strconv.Itoa(base + 60 + n), nil
		}
		return strconv.Itoa(base + n), nil
	}
	ext := strconv.Itoa(base+8) + ";"
	switch {
	case tok == "orange":
		return ext + "5;208", nil
	case tok == "purple":
		return ext + "5;91", nil
	case tok == "gray" || tok == "grey":
		return ext + "5;244", nil
	case strings.HasPrefix(tok, "#") && len(tok) == 7:
		v, err := strconv.ParseUint(tok[1:], 16, 32)
		if err != nil {
			break
		}
		return fmt.Sprintf("%s2;%d;%d;%d", ext, v>>16, v>>8&0xff, v&0xff), nil
	default:
		if n, err := strconv.Atoi(tok); err == nil && n >= 0 && n <= 255 {
			return ext + "5;" + tok, nil
		}
	}
	return "", fmt.Errorf("unknown color %q", tok)
}

// BadgeSGR is the background for an account badge; named colors use the darker badge tones.
func BadgeSGR(name string) (string, error) {
	if n, ok := badge[strings.ToLower(name)]; ok {
		return "48;5;" + strconv.Itoa(n), nil
	}
	return SGR(name, true)
}

// BadgePalette is cycled by account id hash when no color is configured.
var BadgePalette = []int{25, 91, 28, 124, 166, 30, 127, 136, 23, 60}
