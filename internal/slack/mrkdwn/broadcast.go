package mrkdwn

import "strings"

// Backticks right against a letter don't make code ("看`<!channel>`吧"), and
// neither do doubled ones, so what is in them is parsed like any other text.
// A broadcast there would notify everyone when the author only wrote about
// it, so it stays text.

// ticksAround says, for each line and column, whether what is there is
// between backticks: an odd number of runs of them come before it in its
// line, and one more after. In "`x`<!here>`y`" two come before, so <!here>
// is outside. Like countTicks, it is taken from the text up front.
func ticksAround(text string) lineTicks {
	var around lineTicks
	for _, line := range strings.Split(text, "\n") {
		runes := []rune(line)
		last := -1
		for i, r := range runes {
			if r == '`' {
				last = i
			}
		}
		row := make([]bool, len(runes))
		open := false
		for i, r := range runes {
			row[i] = open && i < last
			if r == '`' && (i == 0 || runes[i-1] != '`') {
				open = !open
			}
		}
		around = append(around, row)
	}
	return around
}
