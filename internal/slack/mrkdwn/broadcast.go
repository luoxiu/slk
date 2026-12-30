package mrkdwn

// Backticks right against a letter don't make code ("看`<!channel>`吧"), nor
// do doubled ones, nor a ``` that isn't first in its line, so what is in them
// is parsed like any other text. A broadcast there would notify everyone when
// the author only wrote about it, so it stays text.

// ticksAround says, for each line and column, whether what is there is
// between backticks: an odd number of runs of them come before it in its
// line, and one more after. In "`x`<!here>`y`" two come before, so <!here>
// is outside. Runs of three or more count over the whole text as well.
// Like countTicks, it is taken from the text up front.
func ticksAround(text string) lineTicks {
	runes := []rune(text)
	around := make([]bool, len(runes))
	// between marks the places in runes[from:to] between runs of at least
	// size backticks.
	between := func(from, to, size int) {
		open := -1 // where the last run that opened ends
		for i := from; i < to; {
			end := i
			for end < to && runes[end] == '`' {
				end++
			}
			if end-i < size {
				i = max(end, i+1)
				continue
			}
			if open < 0 {
				open = end
			} else {
				for k := open; k < i; k++ {
					around[k] = true
				}
				open = -1
			}
			i = end
		}
	}
	start := 0
	for i, r := range runes {
		if r == '\n' || r == '\r' {
			between(start, i, 1)
			start = i + 1
		}
	}
	between(start, len(runes), 1)
	between(0, len(runes), 3)

	lines := lineTicks{nil}
	for i, r := range runes {
		line := &lines[len(lines)-1]
		*line = append(*line, around[i])
		if r == '\n' {
			lines = append(lines, nil)
		}
	}
	return lines
}
