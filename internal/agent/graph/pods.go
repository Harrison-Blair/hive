package graph

import (
	"slices"
	"sort"
	"strings"

	"github.com/Harrison-Blair/hive/internal/agent/list"
)

// HomeTitle is the title of the pod of the agents outside each project pod.
const HomeTitle = "home"

const coordinatorSuffix = "-coordinator"

// Pod is one column of the graph: the agents of a project, or of home.
type Pod struct {
	Title string
	Roots []*Node
}

// Node is one card of a pod and the cards of its children in the same pod.
type Node struct {
	Entry    list.Entry
	Children []*Node
}

// Order returns the nodes of the pod in the order of the cards on the screen
// in list mode, with the checkout top directory of each agent in tops: each
// card, then the cards of its children, a box of one checkout as one child,
// and then the cards below the box. With no box, it is the pre-order.
func (p Pod) Order(tops map[string]string) []*Node {
	return cards(p.units(tops))
}

func cards(units []*unit) []*Node {
	var nodes []*Node
	for _, u := range units {
		if u.card != nil {
			nodes = append(nodes, u.card)
		} else {
			nodes = append(nodes, cards(u.box)...)
		}
		nodes = append(nodes, cards(u.below)...)
	}
	return nodes
}

// unit is one item of a row of cards: a card and the units of its children,
// or a box of the agents of one group and the units of the agents that they
// started in other checkouts.
type unit struct {
	// card is the agent of a card, or nil for a box.
	card *Node
	// box holds the card units of the first members of a box. The below of
	// a member holds its children in the box.
	box []*unit
	// below holds the units of the children of a card, or of the children of
	// the members of a box in other checkouts.
	below []*unit
}

// first returns the first agent of u.
func (u *unit) first() *Node {
	if u.card != nil {
		return u.card
	}
	return u.box[0].first()
}

// units returns the units of the roots of the pod. A root is never in a
// box.
func (p Pod) units(tops map[string]string) []*unit {
	out := make([]*unit, len(p.Roots))
	for i, root := range p.Roots {
		out[i] = &unit{card: root, below: group(root.Children, tops)}
	}
	return out
}

// group returns the units of the children nodes of one parent, in name
// order of their first agent. The children with one checkout top directory
// are one box when they are two or more, or when the one child started an
// agent in the same checkout. Each other child is a card. A child with no
// top directory is in no box.
func group(nodes []*Node, tops map[string]string) []*unit {
	var out []*unit
	var order []string
	classes := map[string][]*Node{}
	for _, n := range nodes {
		top := tops[n.Entry.Name]
		if top == "" {
			out = append(out, &unit{card: n, below: group(n.Children, tops)})
			continue
		}
		if classes[top] == nil {
			order = append(order, top)
		}
		classes[top] = append(classes[top], n)
	}
	for _, top := range order {
		class := classes[top]
		inTop := func(c *Node) bool { return tops[c.Entry.Name] == top }
		if len(class) == 1 && !slices.ContainsFunc(class[0].Children, inTop) {
			out = append(out, &unit{card: class[0], below: group(class[0].Children, tops)})
			continue
		}
		box := &unit{}
		for _, n := range class {
			box.box = append(box.box, member(n, top, tops, &box.below))
		}
		sortUnits(box.below)
		out = append(out, box)
	}
	sortUnits(out)
	return out
}

// member returns the card unit of n in the box of the checkout top, with its
// children in top below it. It adds the units of its other children to
// exits.
func member(n *Node, top string, tops map[string]string, exits *[]*unit) *unit {
	u := &unit{card: n}
	var others []*Node
	for _, c := range n.Children {
		if tops[c.Entry.Name] == top {
			u.below = append(u.below, member(c, top, tops, exits))
		} else {
			others = append(others, c)
		}
	}
	*exits = append(*exits, group(others, tops)...)
	return u
}

func sortUnits(units []*unit) {
	sort.SliceStable(units, func(i, j int) bool { return units[i].first().Entry.Name < units[j].first().Entry.Name })
}

// Pods groups the entries into pods. An agent named <project>-coordinator
// starts the pod of that project, and each descendant of it through the
// parent field joins that pod. Each other agent is in the home pod. The
// project pods come in title order, then home. Inside a pod, an agent is a
// child of its parent when the parent is in the same pod and the parent chain
// has no cycle. Otherwise it is a root.
func Pods(entries []list.Entry) []Pod {
	sorted := append([]list.Entry(nil), entries...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	byName := make(map[string]list.Entry, len(sorted))
	for _, e := range sorted {
		byName[e.Name] = e
	}
	podOf := func(name string) string {
		seen := map[string]bool{}
		for name != "" && !seen[name] {
			seen[name] = true
			if project, ok := strings.CutSuffix(name, coordinatorSuffix); ok && project != "" {
				return project
			}
			name = byName[name].Parent
		}
		return HomeTitle
	}
	// cyclic reports whether the parent chain of name comes back to name.
	cyclic := func(name string) bool {
		seen := map[string]bool{}
		for at := byName[name].Parent; at != "" && !seen[at]; at = byName[at].Parent {
			if at == name {
				return true
			}
			seen[at] = true
		}
		return false
	}
	nodes := make(map[string]*Node, len(sorted))
	for _, e := range sorted {
		nodes[e.Name] = &Node{Entry: e}
	}
	pods := map[string]*Pod{}
	for _, e := range sorted {
		title := podOf(e.Name)
		pod := pods[title]
		if pod == nil {
			pod = &Pod{Title: title}
			pods[title] = pod
		}
		parent, ok := nodes[e.Parent]
		if ok && podOf(e.Parent) == title && !cyclic(e.Name) {
			parent.Children = append(parent.Children, nodes[e.Name])
			continue
		}
		pod.Roots = append(pod.Roots, nodes[e.Name])
	}
	titles := make([]string, 0, len(pods))
	for title := range pods {
		if title != HomeTitle {
			titles = append(titles, title)
		}
	}
	sort.Strings(titles)
	if pods[HomeTitle] != nil {
		titles = append(titles, HomeTitle)
	}
	out := make([]Pod, 0, len(titles))
	for _, title := range titles {
		out = append(out, *pods[title])
	}
	return out
}
