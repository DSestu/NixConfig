package state

import (
	"regexp"
	"strings"
)

var (
	fence    = regexp.MustCompile("(?ms)^\\s*```.*?(^\\s*```\\s*$|\\z)")
	blank    = regexp.MustCompile(`\n\s*\n`)
	sentence = regexp.MustCompile("[.!?]+[\"'”’)*_`]*(\\s+|$)")
	lead     = regexp.MustCompile(`(?i)^[*_\s]*next[*_]*\s*:[*_\s]*`)
	question = regexp.MustCompile(`\?[)*_]*$`)
	// What an agent writes when it cannot go on without a reply.
	request = regexp.MustCompile(`(?i)\breply (with\b|[a-d]\b|["“'‘*` + "`" + `])|\b(say|write|answer|type) ["“]|\btell me (which|whether|what|how|where|when|your)\b|\bsend me\b|\bpaste\b|\byour call\b|\bup to you\b|\b(need|waiting for) your\b|\b(pick|choose) (one|a|an|between)\b|\bplease (run|confirm|approve|choose|sign|log|answer)\b`)
	// "If it looks wrong, tell me" is an offer: the work is done.
	offer = regexp.MustCompile(`(?i)^if\b|\bif (it|that|this|anything|something|you|there)\b`)
)

// asks returns what a message that ended a turn wants from the user, or "". It reads only the
// end, where agents put it. When unsure it asks: a missed question leaves an agent idle.
func asks(msg string) string {
	found := ""
	for _, block := range ending(msg, 3) {
		for _, line := range strings.Split(block, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, ">") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "|") {
				continue
			}
			line = marker.ReplaceAllString(line, "")
			for from := 0; from < len(line); {
				end := len(line)
				if at := sentence.FindStringIndex(line[from:]); at != nil {
					end = from + at[1]
				}
				s := strings.TrimSpace(line[from:end])
				from = end
				s = lead.ReplaceAllString(s, "")
				inCode := strings.Count(s, "`")%2 == 1 || strings.HasSuffix(s, "`")
				if question.MatchString(s) && !inCode || request.MatchString(s) && !offer.MatchString(s) {
					found = s // the last one is what the agent waits for
				}
			}
		}
	}
	return plain(found)
}

// ending returns the last n paragraphs or lists, without code.
func ending(msg string, n int) []string {
	blocks := blank.Split(strings.TrimSpace(fence.ReplaceAllString(msg, "")), -1)
	return blocks[max(0, len(blocks)-n):]
}

// lastPart is shown when T3 waits for an answer but does not say to what.
func lastPart(msg string) string {
	return plain(marker.ReplaceAllString(strings.Join(strings.Fields(ending(msg, 1)[0]), " "), ""))
}

func plain(s string) string {
	return truncate(strings.TrimSpace(strings.ReplaceAll(s, "**", "")), 240)
}
