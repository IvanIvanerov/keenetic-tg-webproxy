package tui

// parseKeys decodes raw terminal bytes into logical key names. It returns any
// trailing incomplete escape sequence in rest so the caller can prepend the
// next read.
func parseKeys(buf []byte) (keys []string, rest []byte) {
	i := 0
	for i < len(buf) {
		b := buf[i]
		switch {
		case b == 0x1b:
			if i+1 >= len(buf) {
				return keys, append([]byte(nil), buf[i:]...)
			}
			next := buf[i+1]
			if next == '[' || next == 'O' {
				j := i + 2
				for j < len(buf) && !(buf[j] >= 0x40 && buf[j] <= 0x7e) {
					j++
				}
				if j >= len(buf) {
					return keys, append([]byte(nil), buf[i:]...)
				}
				sequence := string(buf[i : j+1])
				if name := escapeKeyName(sequence); name != "" {
					keys = append(keys, name)
				}
				i = j + 1
				continue
			}
			// Alt+key or unknown two-byte sequence: ignore it.
			i += 2
		case b == 0x03:
			keys = append(keys, "ctrl+c")
			i++
		case b == 0x09:
			keys = append(keys, "tab")
			i++
		case b == 0x0d || b == 0x0a:
			keys = append(keys, "enter")
			i++
		case b == 0x7f || b == 0x08:
			keys = append(keys, "backspace")
			i++
		case b >= 0x20 && b <= 0x7e:
			keys = append(keys, string(b))
			i++
		default:
			// Ignore other control bytes and UTF-8 continuation bytes.
			i++
		}
	}
	return keys, nil
}

func escapeKeyName(sequence string) string {
	switch sequence {
	case "\x1b[A", "\x1bOA":
		return "up"
	case "\x1b[B", "\x1bOB":
		return "down"
	case "\x1b[C", "\x1bOC":
		return "right"
	case "\x1b[D", "\x1bOD":
		return "left"
	case "\x1b[Z":
		return "backtab"
	case "\x1b[5~":
		return "pgup"
	case "\x1b[6~":
		return "pgdn"
	case "\x1b[H", "\x1b[1~", "\x1bOH":
		return "home"
	case "\x1b[F", "\x1b[4~", "\x1bOF":
		return "end"
	default:
		return ""
	}
}
