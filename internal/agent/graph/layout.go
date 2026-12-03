package graph

import (
	"github.com/Harrison-Blair/hive/internal/lib/canvas"
	"github.com/Harrison-Blair/hive/internal/lib/style"
)

// span is the place of one card in the pod area: its first row, its first
// column, and its width.
type span struct {
	top, left, width int
	status           string
}

// board is the drawn pod area: its lines, its width, and the place of each
// card.
type board struct {
	lines []string
	width int
	cards map[string]span
}

// listHeight is the number of rows of u in list mode: its card or box, and
// the units below it, each after one blank row. A box holds its first
// members one below the other with one blank row between them.
func listHeight(u *unit) int {
	h := cardHeight
	if u.card == nil {
		h = 1 + len(u.box)
		for _, m := range u.box {
			h += listHeight(m)
		}
	}
	for _, b := range u.below {
		h += 1 + listHeight(b)
	}
	return h
}

// The track grid: a track is one card column, trackPitch cells apart. A card
// starts cardInset cells right of the first column of its track, and a pod
// box starts at the first column of its first track.
const (
	trackPitch = 40
	cardInset  = 3
)

// drawBoard draws the pods in rows of tracks that fit width, as trees when
// tree is true and else as indented lists. The agents of one group, by the
// checkout top directories in tops, are in one box. A pod goes beside the pod before
// it when its tracks fit in the row, else it starts a new row. Tree cards
// keep their full width; list cards narrow down to minCardWidth to fit. A
// board wider than the screen scrolls sideways.
func drawBoard(pods []Pod, width int, ages map[string]string, selected string, frame int, checkouts, tops map[string]string, tree bool) board {
	d := drawer{ages: ages, selected: selected, frame: frame, cards: map[string]span{}, checkouts: checkouts}
	// sizes holds the tracks, the width, and the height of each pod.
	sizes := make([][3]int, len(pods))
	units := make([][]*unit, len(pods))
	for i, p := range pods {
		units[i] = p.units(tops)
	}
	if tree {
		d.cw = cardWidth
		for i := range pods {
			n := tracks(units[i])
			sizes[i] = [3]int{n, trackPitch*n - 1, 2 + height(units[i])}
		}
	} else {
		d.cw = min(cardWidth, max(minCardWidth, width-2*cardInset))
		for i, roots := range units {
			h := 2 + len(roots) - 1
			for _, root := range roots {
				h += listHeight(root)
			}
			sizes[i] = [3]int{1, d.cw + 2*cardInset, h}
		}
	}
	perRow := max(1, (width+1)/trackPitch)
	// at holds the column and the row of pods of each pod.
	at := make([][2]int, len(pods))
	var rowHeights []int
	track, boardWidth := 0, 0
	for i, size := range sizes {
		if len(rowHeights) == 0 || track > 0 && track+size[0] > perRow {
			rowHeights = append(rowHeights, 0)
			track = 0
		}
		row := len(rowHeights) - 1
		at[i] = [2]int{track * trackPitch, row}
		rowHeights[row] = max(rowHeights[row], size[2])
		boardWidth = max(boardWidth, at[i][0]+size[1])
		track += size[0]
	}
	rowTops := make([]int, len(rowHeights))
	total := 0
	for i, h := range rowHeights {
		rowTops[i] = total
		total += h
	}
	d.c = canvas.New(boardWidth, total)
	for i, p := range pods {
		x, y, h := at[i][0], rowTops[at[i][1]], rowHeights[at[i][1]]
		d.box(p.Title, x, y, sizes[i][1], h)
		if tree {
			d.layer(units[i], x+cardInset, y+1)
			continue
		}
		top := y + 1
		for _, root := range units[i] {
			d.listed(root, x+cardInset+d.cw, 0, top)
			top += listHeight(root) + 1
		}
	}
	return board{lines: d.c.Lines(), width: boardWidth, cards: d.cards}
}

type drawer struct {
	c         *canvas.Canvas
	ages      map[string]string
	selected  string
	frame     int
	cw        int
	cards     map[string]span
	checkouts map[string]string
	// inset narrows each list card after the minimum width: 2 in a box.
	inset int
}

// box draws the border of a pod or of a group and its title.
func (d *drawer) box(title string, x, y, w, h int) {
	d.c.Box(x, y, w, h, []rune("╭╮╰╯─│"), style.Border)
	d.c.Text(x+2, y, " "+canvas.Clip(title, w-6)+" ", "", w-4)
}

// title is the title of the box u: the checkout of its first agent.
func (d *drawer) title(u *unit) string {
	return d.checkouts[u.first().Entry.Name]
}

// card draws the card of n at x, y with width w and records its span.
func (d *drawer) card(n *Node, x, y, w int) {
	drawCard(d.c, x, y, w, n.Entry, d.ages[n.Entry.Name], n.Entry.Name == d.selected, d.frame, d.checkouts[n.Entry.Name])
	d.cards[n.Entry.Name] = span{top: y, left: x, width: w, status: n.Entry.Status}
}

// listWidth is the width of a list card at depth: 3 narrower than its parent
// down to minCardWidth, and no narrower after depth 5, then inset narrower.
func (d *drawer) listWidth(depth int) int {
	return max(minCardWidth, d.cw-cardInset*min(depth, 5)) - d.inset
}

// listed draws u in list mode from row y, its card or box at depth ending in
// column end - 1, and the units below it, each 3 columns right of u and
// ending in the same column. A box starts in the first column of a card at
// that depth and ends one column right of the cards. It holds its first
// members one below the other, 2 columns right of its left edge. A rail in the second column of u joins
// each unit below it that starts 3 columns right of u, with a tick in the
// middle row of its card, or of the first card of its box. A rail below a box
// starts at its bottom edge.
func (d *drawer) listed(u *unit, end, depth, y int) {
	x := end - d.listWidth(depth)
	bottom := y + cardHeight - 1
	if u.card != nil {
		d.card(u.card, x, y, end-x)
	} else {
		inner := *d
		inner.inset += 2
		top := y + 1
		for _, m := range u.box {
			inner.listed(m, end, depth, top)
			top += listHeight(m) + 1
		}
		bottom = top - 1
		d.box(d.title(u), x, y, end-x+2, bottom-y+1)
	}
	if len(u.below) == 0 {
		return
	}
	row := bottom + 1
	var ticks []int
	for _, b := range u.below {
		top := row + 1
		d.listed(b, end, depth+1, top)
		tick := top + 2
		if b.card == nil {
			tick++
		}
		ticks = append(ticks, tick)
		row = top + listHeight(b)
	}
	if end-d.listWidth(depth+1)-x < cardInset {
		return
	}
	if u.card == nil {
		d.c.Set(x+1, bottom, '┬', style.Border)
	}
	last := ticks[len(ticks)-1]
	for r := bottom + 1; r < last; r++ {
		d.c.Set(x+1, r, '│', style.Border)
	}
	for _, r := range ticks {
		d.c.Set(x+1, r, '├', style.Border)
		d.c.Set(x+2, r, '─', style.Border)
	}
	d.c.Set(x+1, last, '╰', style.Border)
}
