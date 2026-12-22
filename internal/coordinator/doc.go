// Package coordinator runs bare hive: it updates the harness CLIs, picks the
// harness and the model, writes the coordinator record, and runs the
// harness in place of the process.
//
// The updates end before the picker opens. Each CLI on PATH gets one line above
// the picker: "✓ NAME", or "✗ NAME: update failed (CAUSE)" with the last lines
// of its output below it. A failed update does not stop the start.
//
// The picker has two steps in one rounded box of 62 × 15 cells with a key
// line under it, in the palette of internal/lib/style that the agent graph
// uses. Each step has the same size. In a smaller pane the box takes the pane
// width and loses rows until the box and the key line fit, and a last guard
// cuts the view to the pane size, so the view never goes outside the pane.
// From 5 rows the harness and model lists scroll so the cursor row stays in
// the box, and each step keeps its cursor row: ▸, the ▏ of a typed field, or
// the spinner. From 24 columns the rows also keep one drop order. A list row
// that is too narrow drops the last model column of step 1 first, then
// "✓ last", and then cuts the name with …, keeping its first cell; ▸ always
// stays. The filter row drops its count and then its label, and the model
// input row its label, before either cuts the start of the typed text; ▏
// always stays. In a narrower pane the layout is best effort, and below 5
// rows the picker promises only that the view stays inside the pane.
// The title in the top edge names the step. Step 1 lists the harnesses
// claude, codex, and pi, each in its harness colour, with the last model of
// each harness, or – when it has none. Enter lists the models of the chosen
// harness behind a spinner. Step 2 lists the models under a type-to-filter
// row, with an Other… row for a typed model name. The cursor starts on the
// last model of that harness. When the model list fails, step 2 shows the
// cause and asks for a typed name. ▸ and bold mark the cursor. "✓ last"
// marks the last-started harness on step 1 and the last model of the open
// harness on step 2. Enter on a model ends the picker with the choice.
// Esc goes back one step, or clears the filter first, and quits on step 1.
// Ctrl+C quits from any step.
//
// The model list comes from Models of the harness profile in
// internal/lib/harness, which asks the CLI of that harness.
// update.go updates the harness CLIs and writes the lines of the results.
// choice.go reads and writes the last choice and the last model of each
// harness at <home>/coordinator-choice.json.
// picker.go is the Bubble Tea picker.
// name.go resolves the coordinator name from the start directory and guards
// the record of that name.
// launch.go saves the coordinator record, labels its tab, and starts the harness
// in this pane. exec_unix.go replaces the process; exec_windows.go runs the
// harness as a child and returns its exit status.
package coordinator
