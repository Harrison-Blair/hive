package graph

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Harrison-Blair/hive/internal/agent/list"
)

// checkoutsOf gives each agent of entries the checkout label and the top
// directory of its group name in groups: name -> {label, top}.
func checkoutsOf(groups map[string][2]string) (map[string]string, map[string]string) {
	labels, tops := map[string]string{}, map[string]string{}
	for name, g := range groups {
		labels[name], tops[name] = g[0], g[1]
	}
	return labels, tops
}

var (
	onMain  = [2]string{"main", "/src/hive"}
	onFeatA = [2]string{"feat/a", "/wt/feat-a"}
	onFeatB = [2]string{"feat/b", "/wt/feat-b"}
)

func pictureA() ([]list.Entry, map[string][2]string) {
	return []list.Entry{
		entry("hive-coordinator", "", "idle", "pi", "m", 0),
		entry("builder-a", "hive-coordinator", "idle", "pi", "m", 0),
		entry("reviewer-a", "hive-coordinator", "idle", "pi", "m", 0),
		entry("builder-b", "hive-coordinator", "idle", "pi", "m", 0),
		entry("reviewer-b", "hive-coordinator", "idle", "pi", "m", 0),
	}, map[string][2]string{
		"hive-coordinator": onMain, "builder-a": onFeatA, "reviewer-a": onFeatA, "builder-b": onFeatB, "reviewer-b": onFeatB,
	}
}

// pictureB is picture A without feat/b, and tester-a, which builder-a
// started in feat/a.
func pictureB() ([]list.Entry, map[string][2]string) {
	entries, groups := pictureA()
	entries = append(entries[:3], entry("tester-a", "builder-a", "idle", "pi", "m", 0))
	delete(groups, "builder-b")
	delete(groups, "reviewer-b")
	groups["tester-a"] = onFeatA
	return entries, groups
}

func drawGroups(entries []list.Entry, groups map[string][2]string, width int, tree bool) board {
	labels, tops := checkoutsOf(groups)
	return drawBoard(Pods(entries), width, nil, "", 0, labels, tops, tree)
}

func wantPicture(t *testing.T, b board, lines ...string) {
	t.Helper()
	want := strings.Join(lines, "\n")
	if got := stripped(b.lines); got != want {
		t.Fatalf("board =\n%s\nwant\n%s", got, want)
	}
}

// TestTreeBoxesTheChildrenOfOneCheckout is picture A at real size: one box
// for feat/a and one for feat/b, each two tracks, and one join from the
// coordinator to the top edge of each box.
func TestTreeBoxesTheChildrenOfOneCheckout(t *testing.T) {
	entries, groups := pictureA()
	wantPicture(t, drawGroups(entries, groups, 200, true),
		"╭─ hive ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────╮",
		"│  ╭───────────────────────────────╮                                                                                                                          │",
		"│  │ ○ coordinator                 │                                                                                                                          │",
		"│  │ main                          │                                                                                                                          │",
		"│  │ pi · m                        │                                                                                                                          │",
		"│  ╰───────────────────────────────╯                                                                                                                          │",
		"│                  ├───────────────────────────────────────────────────────────────────────────────╮                                                          │",
		"│╭─ feat/a ──────────────────────────────────────────────────────────────────╮   ╭─ feat/b ──────────────────────────────────────────────────────────────────╮│",
		"││ ╭───────────────────────────────╮       ╭───────────────────────────────╮ │   │ ╭───────────────────────────────╮       ╭───────────────────────────────╮ ││",
		"││ │ ○ builder-a                   │       │ ○ reviewer-a                  │ │   │ │ ○ builder-b                   │       │ ○ reviewer-b                  │ ││",
		"││ │ feat/a                        │       │ feat/a                        │ │   │ │ feat/b                        │       │ feat/b                        │ ││",
		"││ │ pi · m                        │       │ pi · m                        │ │   │ │ pi · m                        │       │ pi · m                        │ ││",
		"││ ╰───────────────────────────────╯       ╰───────────────────────────────╯ │   │ ╰───────────────────────────────╯       ╰───────────────────────────────╯ ││",
		"│╰───────────────────────────────────────────────────────────────────────────╯   ╰───────────────────────────────────────────────────────────────────────────╯│",
		"╰─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────╯",
	)
}

// TestTreeBoxGrowsDownWithAChildInTheSameCheckout is picture B: tester-a,
// which builder-a started in feat/a, is in the box below builder-a.
func TestTreeBoxGrowsDownWithAChildInTheSameCheckout(t *testing.T) {
	entries, groups := pictureB()
	wantPicture(t, drawGroups(entries, groups, 200, true),
		"╭─ hive ──────────────────────────────────────────────────────────────────────╮",
		"│  ╭───────────────────────────────╮                                          │",
		"│  │ ○ coordinator                 │                                          │",
		"│  │ main                          │                                          │",
		"│  │ pi · m                        │                                          │",
		"│  ╰───────────────────────────────╯                                          │",
		"│                  │                                                          │",
		"│╭─ feat/a ──────────────────────────────────────────────────────────────────╮│",
		"││ ╭───────────────────────────────╮       ╭───────────────────────────────╮ ││",
		"││ │ ○ builder-a                   │       │ ○ reviewer-a                  │ ││",
		"││ │ feat/a                        │       │ feat/a                        │ ││",
		"││ │ pi · m                        │       │ pi · m                        │ ││",
		"││ ╰───────────────────────────────╯       ╰───────────────────────────────╯ ││",
		"││                 │                                                         ││",
		"││ ╭───────────────────────────────╮                                         ││",
		"││ │ ○ tester-a                    │                                         ││",
		"││ │ feat/a                        │                                         ││",
		"││ │ pi · m                        │                                         ││",
		"││ ╰───────────────────────────────╯                                         ││",
		"│╰───────────────────────────────────────────────────────────────────────────╯│",
		"╰─────────────────────────────────────────────────────────────────────────────╯",
	)
}

// TestTreeSingleCardBesideABoxIsInTheCardRow is picture C: probe, alone on
// the checkout of the coordinator, has no box and is in the row of the cards
// of the box, and the coordinator is in no box.
func TestTreeSingleCardBesideABoxIsInTheCardRow(t *testing.T) {
	entries, groups := pictureA()
	entries = append(entries[:3], entry("probe", "hive-coordinator", "idle", "pi", "m", 0))
	groups["probe"] = onMain
	wantPicture(t, drawGroups(entries, groups, 200, true),
		"╭─ hive ──────────────────────────────────────────────────────────────────────────────────────────────────────────────╮",
		"│  ╭───────────────────────────────╮                                                                                  │",
		"│  │ ○ coordinator                 │                                                                                  │",
		"│  │ main                          │                                                                                  │",
		"│  │ pi · m                        │                                                                                  │",
		"│  ╰───────────────────────────────╯                                                                                  │",
		"│                  ├───────────────────────────────────────────────────────────────────────────────╮                  │",
		"│╭─ feat/a ──────────────────────────────────────────────────────────────────╮                     │                  │",
		"││ ╭───────────────────────────────╮       ╭───────────────────────────────╮ │     ╭───────────────────────────────╮  │",
		"││ │ ○ builder-a                   │       │ ○ reviewer-a                  │ │     │ ○ probe                       │  │",
		"││ │ feat/a                        │       │ feat/a                        │ │     │ main                          │  │",
		"││ │ pi · m                        │       │ pi · m                        │ │     │ pi · m                        │  │",
		"││ ╰───────────────────────────────╯       ╰───────────────────────────────╯ │     ╰───────────────────────────────╯  │",
		"│╰───────────────────────────────────────────────────────────────────────────╯                                        │",
		"╰─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────╯",
	)
}

// TestTreeTwoChildrenOnTheCheckoutOfTheRootAreOneBox: probe and probe-2 on
// main below the coordinator on main make one main box, and the coordinator
// stays out of it.
func TestTreeTwoChildrenOnTheCheckoutOfTheRootAreOneBox(t *testing.T) {
	entries := []list.Entry{
		entry("hive-coordinator", "", "idle", "pi", "m", 0),
		entry("probe", "hive-coordinator", "idle", "pi", "m", 0),
		entry("probe-2", "hive-coordinator", "idle", "pi", "m", 0),
	}
	groups := map[string][2]string{"hive-coordinator": onMain, "probe": onMain, "probe-2": onMain}
	wantPicture(t, drawGroups(entries, groups, 200, true),
		"╭─ hive ──────────────────────────────────────────────────────────────────────╮",
		"│  ╭───────────────────────────────╮                                          │",
		"│  │ ○ coordinator                 │                                          │",
		"│  │ main                          │                                          │",
		"│  │ pi · m                        │                                          │",
		"│  ╰───────────────────────────────╯                                          │",
		"│                  │                                                          │",
		"│╭─ main ────────────────────────────────────────────────────────────────────╮│",
		"││ ╭───────────────────────────────╮       ╭───────────────────────────────╮ ││",
		"││ │ ○ probe                       │       │ ○ probe-2                     │ ││",
		"││ │ main                          │       │ main                          │ ││",
		"││ │ pi · m                        │       │ pi · m                        │ ││",
		"││ ╰───────────────────────────────╯       ╰───────────────────────────────╯ ││",
		"│╰───────────────────────────────────────────────────────────────────────────╯│",
		"╰─────────────────────────────────────────────────────────────────────────────╯",
	)
}

// TestTreeChildInAnotherCheckoutGoesBelowTheBox is picture D: scout, which
// builder-a started in another checkout, is below the box and joins its
// bottom edge.
func TestTreeChildInAnotherCheckoutGoesBelowTheBox(t *testing.T) {
	entries, groups := pictureB()
	entries = append(entries, entry("scout", "builder-a", "idle", "pi", "m", 0))
	groups["scout"] = [2]string{"scratch/s", "/wt/scratch-s"}
	wantPicture(t, drawGroups(entries, groups, 200, true),
		"╭─ hive ──────────────────────────────────────────────────────────────────────╮",
		"│  ╭───────────────────────────────╮                                          │",
		"│  │ ○ coordinator                 │                                          │",
		"│  │ main                          │                                          │",
		"│  │ pi · m                        │                                          │",
		"│  ╰───────────────────────────────╯                                          │",
		"│                  │                                                          │",
		"│╭─ feat/a ──────────────────────────────────────────────────────────────────╮│",
		"││ ╭───────────────────────────────╮       ╭───────────────────────────────╮ ││",
		"││ │ ○ builder-a                   │       │ ○ reviewer-a                  │ ││",
		"││ │ feat/a                        │       │ feat/a                        │ ││",
		"││ │ pi · m                        │       │ pi · m                        │ ││",
		"││ ╰───────────────────────────────╯       ╰───────────────────────────────╯ ││",
		"││                 │                                                         ││",
		"││ ╭───────────────────────────────╮                                         ││",
		"││ │ ○ tester-a                    │                                         ││",
		"││ │ feat/a                        │                                         ││",
		"││ │ pi · m                        │                                         ││",
		"││ ╰───────────────────────────────╯                                         ││",
		"│╰─────────────────┬─────────────────────────────────────────────────────────╯│",
		"│                  │                                                          │",
		"│  ╭───────────────────────────────╮                                          │",
		"│  │ ○ scout                       │                                          │",
		"│  │ scratch/s                     │                                          │",
		"│  │ pi · m                        │                                          │",
		"│  ╰───────────────────────────────╯                                          │",
		"╰─────────────────────────────────────────────────────────────────────────────╯",
	)
}

// TestListBoxesAGroupOneCardBelowTheOther draws picture B with probe on main
// in list mode: the cards of feat/a one below the other in one box, which
// the rail of the coordinator joins one time.
func TestListBoxesAGroupOneCardBelowTheOther(t *testing.T) {
	entries, groups := pictureB()
	entries = append(entries, entry("probe", "hive-coordinator", "idle", "pi", "m", 0))
	groups["probe"] = onMain
	wantPicture(t, drawGroups(entries, groups, 132, false),
		"╭─ hive ──────────────────────────────╮",
		"│  ╭───────────────────────────────╮  │",
		"│  │ ○ coordinator                 │  │",
		"│  │ main                          │  │",
		"│  │ pi · m                        │  │",
		"│  ╰───────────────────────────────╯  │",
		"│   │                                 │",
		"│   │ ╭─ feat/a ─────────────────────╮│",
		"│   │ │ ╭──────────────────────────╮ ││",
		"│   │ │ │ ○ builder-a              │ ││",
		"│   ├─│ │ feat/a                   │ ││",
		"│   │ │ │ pi · m                   │ ││",
		"│   │ │ ╰──────────────────────────╯ ││",
		"│   │ │  │                           ││",
		"│   │ │  │ ╭───────────────────────╮ ││",
		"│   │ │  │ │ ○ tester-a            │ ││",
		"│   │ │  ╰─│ feat/a                │ ││",
		"│   │ │    │ pi · m                │ ││",
		"│   │ │    ╰───────────────────────╯ ││",
		"│   │ │                              ││",
		"│   │ │ ╭──────────────────────────╮ ││",
		"│   │ │ │ ○ reviewer-a             │ ││",
		"│   │ │ │ feat/a                   │ ││",
		"│   │ │ │ pi · m                   │ ││",
		"│   │ │ ╰──────────────────────────╯ ││",
		"│   │ ╰──────────────────────────────╯│",
		"│   │                                 │",
		"│   │ ╭────────────────────────────╮  │",
		"│   │ │ ○ probe                    │  │",
		"│   ╰─│ main                       │  │",
		"│     │ pi · m                     │  │",
		"│     ╰────────────────────────────╯  │",
		"╰─────────────────────────────────────╯",
	)
}

// TestGroupsNeedTheSameTopDirectory: the children a and b of r show main,
// but in two directories, and c and d are outside Git. No pair is one
// group, so the board has no box.
func TestGroupsNeedTheSameTopDirectory(t *testing.T) {
	entries := []list.Entry{
		entry("r", "", "idle", "pi", "m", 0),
		entry("a", "r", "idle", "pi", "m", 0), entry("b", "r", "idle", "pi", "m", 0),
		entry("c", "r", "idle", "pi", "m", 0), entry("d", "r", "idle", "pi", "m", 0),
	}
	groups := map[string][2]string{
		"r": onMain, "a": {"main", "/src/one"}, "b": {"main", "/src/two"},
		"c": {"no checkout", ""}, "d": {"no checkout", ""},
	}
	b := drawGroups(entries, groups, 200, true)
	for _, line := range b.lines {
		if strings.Contains(line, "─ main ") || strings.Contains(line, "─ no checkout ") {
			t.Fatalf("board has a box:\n%s", stripped(b.lines))
		}
	}
	labels, _ := checkoutsOf(groups)
	if got, want := stripped(b.lines), stripped(drawBoard(Pods(entries), 200, nil, "", 0, labels, nil, true).lines); got != want {
		t.Fatalf("board =\n%s\nwant the board with no group\n%s", got, want)
	}
}

// TestGroupsOfTheBrief checks the links of decision 2 on one pod: the roots
// q and r are in no box, and neither is q1, the one child of q on the
// checkout of q; the children a and b of r on x are one box with a1, the
// child of a on x; a2, the child of a on y, is a card below the box.
func TestGroupsOfTheBrief(t *testing.T) {
	entries := []list.Entry{
		entry("r", "", "idle", "pi", "m", 0),
		entry("a", "r", "idle", "pi", "m", 0), entry("b", "r", "idle", "pi", "m", 0),
		entry("a1", "a", "idle", "pi", "m", 0), entry("a2", "a", "idle", "pi", "m", 0),
		entry("q", "", "idle", "pi", "m", 0), entry("q1", "q", "idle", "pi", "m", 0),
	}
	x, y := [2]string{"x", "/x"}, [2]string{"y", "/y"}
	_, tops := checkoutsOf(map[string][2]string{"r": x, "a": x, "b": x, "a1": x, "a2": y, "q": x, "q1": x})
	pods := Pods(entries)
	if len(pods) != 1 {
		t.Fatalf("%d pods; want the home pod", len(pods))
	}
	// shape writes a card as its name and the units below it in
	// parentheses, and a box as box[...] with its members.
	var shape func([]*unit) string
	shape = func(units []*unit) string {
		var parts []string
		for _, u := range units {
			s := ""
			if u.card != nil {
				s = u.card.Entry.Name
			} else {
				s = "box[" + shape(u.box) + "]"
			}
			if len(u.below) > 0 {
				s += "(" + shape(u.below) + ")"
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, " ")
	}
	if got, want := shape(pods[0].units(tops)), "q(q1) r(box[a(a1) b](a2))"; got != want {
		t.Fatalf("units = %s; want %s", got, want)
	}
	var names []string
	for _, n := range pods[0].Order(tops) {
		names = append(names, n.Entry.Name)
	}
	if got := strings.Join(names, ","); got != "q,q1,r,a,a1,b,a2" {
		t.Fatalf("order = %s; want q,q1,r,a,a1,b,a2", got)
	}
}

// boxedModel is a model of picture D in tree mode after its first fetch and
// the key press that shows the outline.
func boxedModel(t *testing.T, width, height int) Model {
	t.Helper()
	entries, groups := pictureB()
	entries = append(entries, entry("scout", "builder-a", "idle", "pi", "m", 0))
	groups["scout"] = [2]string{"scratch/s", "/wt/scratch-s"}
	labels, tops := checkoutsOf(groups)
	m := New(Options{Fetch: fetchOf(entries), Now: func() time.Time { return clock }})
	m = update(t, m, tea.WindowSizeMsg{Width: width, Height: height})
	m = update(t, m, fetchedMsg{entries: entries, checkouts: labels, tops: tops, at: clock})
	return key(t, key(t, m, 'g'), tea.KeyDown)
}

// TestArrowsReachEachCardInABoxAndTheBoardScrolls walks picture D in a
// screen of 20 rows in tree mode and in list mode, and checks that each
// selected card shows with its heavy edge.
func TestArrowsReachEachCardInABoxAndTheBoardScrolls(t *testing.T) {
	for _, tc := range []struct {
		list  bool
		steps []struct {
			key  rune
			want string
		}
	}{
		{false, []struct {
			key  rune
			want string
		}{{tea.KeyDown, "builder-a"}, {tea.KeyRight, "reviewer-a"}, {tea.KeyDown, "tester-a"}, {tea.KeyDown, "scout"}, {tea.KeyUp, "tester-a"}, {tea.KeyUp, "builder-a"}, {tea.KeyUp, "hive-coordinator"}}},
		{true, []struct {
			key  rune
			want string
		}{{tea.KeyDown, "builder-a"}, {tea.KeyDown, "tester-a"}, {tea.KeyDown, "reviewer-a"}, {tea.KeyDown, "scout"}, {tea.KeyUp, "reviewer-a"}, {tea.KeyUp, "tester-a"}}},
	} {
		m := boxedModel(t, 100, 20)
		if tc.list {
			m = key(t, m, 'g')
		}
		for i, step := range tc.steps {
			m = key(t, m, step.key)
			if m.selected != step.want {
				t.Fatalf("list %v, step %d: selected = %q; want %q", tc.list, i, m.selected, step.want)
			}
			if row := cardRow1(t, m, cardName(step.want)); !strings.Contains(row, "┃ ○ "+cardName(step.want)+" ") {
				t.Fatalf("list %v, step %d: the selected card %s is not on the screen with its heavy edge:\n%s", tc.list, i, step.want, screen(m))
			}
		}
		m = key(t, m, tea.KeyEnter)
		if text := screen(m); !strings.Contains(text, "┏━ "+m.selected+" · esc close") {
			t.Fatalf("list %v: enter shows no details of %s:\n%s", tc.list, m.selected, text)
		}
	}
}

// TestListBoxCardsStayInsideTheBoxAtTheMinimumWidth draws a box in list mode
// where the cards of its depth have the minimum width of 16: at 20 columns
// below the root r, and at 30 columns below the chain n1, n2, n3. The cards
// in the box are 14 wide, 2 columns inside the left edge of the box.
func TestListBoxCardsStayInsideTheBoxAtTheMinimumWidth(t *testing.T) {
	x := [2]string{"x", "/x"}
	t.Run("20 columns", func(t *testing.T) {
		entries := []list.Entry{
			entry("r", "", "idle", "pi", "m", 0),
			entry("a", "r", "idle", "pi", "m", 0), entry("b", "r", "idle", "pi", "m", 0),
		}
		groups := map[string][2]string{"r": onMain, "a": x, "b": x}
		wantPicture(t, drawGroups(entries, groups, 20, false),
			"╭─ home ─────────────╮",
			"│  ╭──────────────╮  │",
			"│  │ ○ r          │  │",
			"│  │ main         │  │",
			"│  │ pi · m       │  │",
			"│  ╰──────────────╯  │",
			"│                    │",
			"│  ╭─ x ────────────╮│",
			"│  │ ╭────────────╮ ││",
			"│  │ │ ○ a        │ ││",
			"│  │ │ x          │ ││",
			"│  │ │ pi · m     │ ││",
			"│  │ ╰────────────╯ ││",
			"│  │                ││",
			"│  │ ╭────────────╮ ││",
			"│  │ │ ○ b        │ ││",
			"│  │ │ x          │ ││",
			"│  │ │ pi · m     │ ││",
			"│  │ ╰────────────╯ ││",
			"│  ╰────────────────╯│",
			"╰────────────────────╯",
		)
	})
	t.Run("30 columns", func(t *testing.T) {
		entries := []list.Entry{
			entry("r", "", "idle", "pi", "m", 0),
			entry("n1", "r", "idle", "pi", "m", 0), entry("n2", "n1", "idle", "pi", "m", 0), entry("n3", "n2", "idle", "pi", "m", 0),
			entry("a", "n3", "idle", "pi", "m", 0), entry("b", "n3", "idle", "pi", "m", 0),
		}
		groups := map[string][2]string{
			"r": onMain, "n1": {"c1", "/c1"}, "n2": {"c2", "/c2"}, "n3": {"c3", "/c3"}, "a": x, "b": x,
		}
		wantPicture(t, drawGroups(entries, groups, 30, false),
			"╭─ home ─────────────────────╮",
			"│  ╭──────────────────────╮  │",
			"│  │ ○ r                  │  │",
			"│  │ main                 │  │",
			"│  │ pi · m               │  │",
			"│  ╰──────────────────────╯  │",
			"│   │                        │",
			"│   │ ╭───────────────────╮  │",
			"│   │ │ ○ n1              │  │",
			"│   ╰─│ c1                │  │",
			"│     │ pi · m            │  │",
			"│     ╰───────────────────╯  │",
			"│      │                     │",
			"│      │ ╭────────────────╮  │",
			"│      │ │ ○ n2           │  │",
			"│      ╰─│ c2             │  │",
			"│        │ pi · m         │  │",
			"│        ╰────────────────╯  │",
			"│                            │",
			"│          ╭──────────────╮  │",
			"│          │ ○ n3         │  │",
			"│          │ c3           │  │",
			"│          │ pi · m       │  │",
			"│          ╰──────────────╯  │",
			"│                            │",
			"│          ╭─ x ────────────╮│",
			"│          │ ╭────────────╮ ││",
			"│          │ │ ○ a        │ ││",
			"│          │ │ x          │ ││",
			"│          │ │ pi · m     │ ││",
			"│          │ ╰────────────╯ ││",
			"│          │                ││",
			"│          │ ╭────────────╮ ││",
			"│          │ │ ○ b        │ ││",
			"│          │ │ x          │ ││",
			"│          │ │ pi · m     │ ││",
			"│          │ ╰────────────╯ ││",
			"│          ╰────────────────╯│",
			"╰────────────────────────────╯",
		)
	})
}
