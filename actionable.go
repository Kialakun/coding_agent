package main

import "strings"

var actionableMarkers = []string{"TODO", "FIX", "DEBUG", "GENERATE", "@ai"}

func hasActionableComment(content string) bool {
	return len(extractActionableComments(content)) > 0
}

func extractActionableComments(content string) []string {
	var comments []string
	for i := 0; i < len(content); {
		switch content[i] {
		case '\'', '"', '`':
			i = skipQuotedString(content, i)
		case '/':
			if i+1 < len(content) && content[i+1] == '/' {
				end := strings.IndexByte(content[i+2:], '\n')
				if end < 0 {
					end = len(content)
				} else {
					end += i + 2
				}
				if startsWithActionableMarker(content[i+2:end], false) {
					comments = append(comments, strings.TrimSpace(content[i:end]))
				}
				i = end
			} else if i+1 < len(content) && content[i+1] == '*' {
				end := strings.Index(content[i+2:], "*/")
				if end < 0 {
					end = len(content)
				} else {
					end += i + 2
				}
				if startsWithActionableMarker(content[i+2:end], true) {
					commentEnd := end
					if end < len(content) {
						commentEnd += 2
					}
					comments = append(comments, strings.TrimSpace(content[i:commentEnd]))
				}
				if end < len(content) {
					i = end + 2
				} else {
					i = end
				}
			} else {
				i++
			}
		case '<':
			if strings.HasPrefix(content[i:], "<!--") {
				end := strings.Index(content[i+4:], "-->")
				if end < 0 {
					end = len(content)
				} else {
					end += i + 4
				}
				if startsWithActionableMarker(content[i+4:end], false) {
					commentEnd := end
					if end < len(content) {
						commentEnd += 3
					}
					comments = append(comments, strings.TrimSpace(content[i:commentEnd]))
				}
				if end < len(content) {
					i = end + 3
				} else {
					i = end
				}
			} else {
				i++
			}
		default:
			i++
		}
	}
	return comments
}

func skipQuotedString(content string, start int) int {
	quote := content[start]
	for i := start + 1; i < len(content); i++ {
		if content[i] == '\\' && quote != '`' {
			i++
			continue
		}
		if content[i] == quote {
			return i + 1
		}
	}
	return len(content)
}

func startsWithActionableMarker(comment string, allowLeadingAsterisks bool) bool {
	comment = strings.TrimLeft(comment, " \t\r\n")
	if allowLeadingAsterisks {
		comment = strings.TrimLeft(comment, "* \t\r\n")
	}
	for _, marker := range actionableMarkers {
		if !strings.HasPrefix(comment, marker) {
			continue
		}
		if len(comment) == len(marker) || !isMarkerWordCharacter(comment[len(marker)]) {
			return true
		}
	}
	return false
}

func isMarkerWordCharacter(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
