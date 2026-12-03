package graph

import (
	"slices"

	"github.com/Harrison-Blair/hive/internal/lib/style"
)

// tracks is the number of tracks of units side by side: a card takes the
// tracks of the units below it, at least one, and a box the tracks of its
// cards or of the units below it, the more.
func tracks(units []*unit) int {
	n := 0
	for _, u := range units {
		w := tracks(u.below)
		if u.card == nil {
			w = max(w, tracks(u.box))
		}
		n += max(1, w)
	}
	return n
}

// boxed reports whether one of units is a box. A card beside a box starts
// one row lower, in the row of the cards of the box.
func boxed(units []*unit) bool {
	return slices.ContainsFunc(units, func(u *unit) bool { return u.card == nil })
}

// height is the number of rows of units side by side in tree mode: one row
// of cards for each depth, one row of joins between two rows of cards, and
// the two edges of each box.
func height(units []*unit) int {
	shift := 0
	if boxed(units) {
		shift = 1
	}
	h := 0
	for _, u := range units {
		uh := shift + cardHeight
		if u.card == nil {
			uh = 2 + height(u.box)
		}
		if len(u.below) > 0 {
			uh += 1 + height(u.below)
		}
		h = max(h, uh)
	}
	return h
}

// layer draws units side by side from the card column x with their tops in
// row y, each on as many tracks as it takes, and returns the card column of
// each. A card beside a box is in the row of the cards of the box, and its
// join line goes on through the row of the top edge.
func (d *drawer) layer(units []*unit, x, y int) []int {
	shift := 0
	if boxed(units) {
		shift = 1
	}
	xs := make([]int, len(units))
	for i, u := range units {
		xs[i] = x
		if u.card != nil && shift > 0 {
			d.c.Set(x+d.cw/2, y, '│', style.Border)
			d.place(u, x, y+1)
		} else {
			d.place(u, x, y)
		}
		x += trackPitch * tracks([]*unit{u})
	}
	return xs
}

// place draws u with its card, or the top edge of its box, at the card
// column x in row y, and the units below it under its first track. A box
// starts 2 columns left of its first card and ends 2 columns right of its
// last card. A join from the bottom edge of a box goes to the units below
// it.
func (d *drawer) place(u *unit, x, y int) {
	bottom := y + cardHeight - 1
	if u.card != nil {
		d.card(u.card, x, y, d.cw)
	} else {
		h := 2 + height(u.box)
		d.box(d.title(u), x-2, y, trackPitch*(tracks(u.box)-1)+d.cw+4, h)
		d.layer(u.box, x, y+1)
		bottom = y + h - 1
		if len(u.below) > 0 {
			d.c.Set(x+d.cw/2, bottom, '┬', style.Border)
		}
	}
	if len(u.below) > 0 {
		d.joins(d.layer(u.below, x, bottom+2), bottom+1)
	}
}

// joins draws the lines in the row bar from the parent, over the first
// child, to the children at the card columns xs.
func (d *drawer) joins(xs []int, bar int) {
	half := d.cw / 2
	first, last := xs[0]+half, xs[len(xs)-1]+half
	if len(xs) == 1 {
		d.c.Set(first, bar, '│', style.Border)
		return
	}
	for col := first + 1; col < last; col++ {
		d.c.Set(col, bar, '─', style.Border)
	}
	d.c.Set(first, bar, '├', style.Border)
	for _, cx := range xs[1 : len(xs)-1] {
		d.c.Set(cx+half, bar, '┬', style.Border)
	}
	d.c.Set(last, bar, '╮', style.Border)
}

// vertical moves the selection delta rows of cards down the screen in tree
// mode: to the card of the next row whose center is closest, the left one on
// a tie. List mode and the details step through the pre-order of the cards.
func (m *Model) vertical(delta int) {
	if m.list || m.details {
		m.step(delta)
		return
	}
	cards := m.board().cards
	from, ok := cards[m.selected]
	if !ok {
		return
	}
	row, found := 0, false
	for _, c := range cards {
		if (c.top-from.top)*delta > 0 && (!found || (c.top-row)*delta < 0) {
			row, found = c.top, true
		}
	}
	if !found {
		return
	}
	center := 2*from.left + from.width
	best, bestSpan := "", span{}
	for name, c := range cards {
		if c.top != row {
			continue
		}
		dist, bestDist := abs(2*c.left+c.width-center), abs(2*bestSpan.left+bestSpan.width-center)
		if best == "" || dist < bestDist || dist == bestDist && c.left < bestSpan.left {
			best, bestSpan = name, c
		}
	}
	m.selected = best
}

// horizontal moves the selection to the closest card delta's way across the
// screen in tree mode whose rows overlap the rows of the selected card. List
// mode and the details jump to the next pod.
func (m *Model) horizontal(delta int) {
	if m.list || m.details {
		m.jump(delta)
		return
	}
	cards := m.board().cards
	from, ok := cards[m.selected]
	if !ok {
		return
	}
	best, bestSpan := "", span{}
	for name, c := range cards {
		if (c.left-from.left)*delta <= 0 || c.top >= from.top+cardHeight || from.top >= c.top+cardHeight {
			continue
		}
		dist, bestDist := abs(c.left-from.left), abs(bestSpan.left-from.left)
		if best == "" || dist < bestDist || dist == bestDist && c.top < bestSpan.top {
			best, bestSpan = name, c
		}
	}
	if best != "" {
		m.selected = best
	}
}

func abs(n int) int {
	return max(n, -n)
}
