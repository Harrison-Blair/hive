// Package graph shows the agents as a live graph of card trees in pods.
//
// The project pod of an agent named <project>-coordinator holds that agent
// and its descendants. The home pod holds each other agent. The model
// refreshes each second, and on r, through the agent list operation. A
// failed refresh keeps the last snapshot on the screen.
//
// The cards and the pods are on a grid of tracks, one card column each, 40
// cells apart. A row of pods holds as many tracks as fit the screen width.
// A box with the branch as its title holds the agents of one group: the
// children of one parent in one checkout top directory, and each agent that
// a member started in that checkout. A root, or a group of one agent, gets
// no box. The children of a parent are units, a box or a single card, in name
// order of their first agent. The graph opens in list mode: a pod is one
// track, each child is up to 3 cells right of its parent and ends in the same
// column, and a box holds the cards of its group one below the other. g
// switches to tree mode, where each unit takes one track for each leaf, each
// parent card is over its first unit, a card beside a box is in the row of
// the cards of the box, and an agent that a member of a box started in
// another checkout is below the box, and back. The board scrolls down and
// sideways to keep the selected card on the screen.
// The footer shows the legend and the keys on one row when both fit, else on
// two rows.
//
//   - pods.go groups the entries into pods of card trees, and the children
//     of each parent into units: boxes of one checkout and single cards.
//   - card.go draws one card on a canvas: glyphs and spinner frames.
//   - checkout.go reads the Git state and the top directory of the checkout
//     of an agent's start directory.
//   - layout.go puts the pods on the tracks of rows that fit the width and
//     draws the stepped lists and boxes of list mode.
//   - tree.go draws the tidy trees and boxes of tree mode and moves the
//     selection across the screen in tree mode.
//   - model.go is the Bubble Tea model: keys, mode, scroll, refresh, clock,
//     spinner, header, footer, and the time of each agent in its current
//     state.
//   - run.go runs the model on the terminal with live entries.
package graph
