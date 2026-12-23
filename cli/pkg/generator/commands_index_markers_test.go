package generator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommandsIndexRegion(t *testing.T) {
	t.Parallel()

	var (
		s = commandsIndex.start
		e = commandsIndex.end
	)

	fenced := "```md\n" + s + "\n" + e + "\n```\n"

	for name, tc := range map[string]struct {
		content    string
		start, end int
		ok         bool
	}{
		"both markers":                   {s + "\n| t |\n" + e + "\n", 0, len(s) + 7, true},
		"indented markers":               {"  " + s + "\n" + e + "\n", 2, len(s) + 3, true},
		"end before start":               {e + "\n" + s + "\n", 0, -1, false},
		"a second start keeps the first": {s + "\n" + s + "\n" + e + "\n", 0, 2*len(s) + 2, true},
		"no end":                         {s + "\n", 0, -1, false},
		"markers only in a fence":        {fenced, -1, -1, false},
		"markers only in a ~~~":          {"~~~\n" + s + "\n" + e + "\n~~~\n", -1, -1, false},
		"a fence before the real":        {fenced + s + "\n" + e + "\n", len(fenced), len(fenced) + len(s) + 1, true},
		"a marker inside prose":          {"see " + s + " and " + e + "\n", -1, -1, false},
		"a ``` inside ~~~ is text":       {"~~~\n```\n~~~\n" + s + "\n" + e + "\n", 12, 13 + len(s), true},
		"an unclosed fence hides":        {"```\n" + s + "\n" + e + "\n", -1, -1, false},
		"a short closer stays inside":    {"````\n```\n" + s + "\n" + e + "\n````\n", -1, -1, false},
		"a closer with text stays":       {"```\n``` x\n" + s + "\n" + e + "\n```\n", -1, -1, false},
		"a longer closer closes":         {"```\n`````\n" + s + "\n" + e + "\n", 10, 11 + len(s), true},
		"inline code opens no fence":     {"```x```\n" + s + "\n" + e + "\n", 8, 9 + len(s), true},
		"a ~~~ info string holds a `":    {"~~~ a`b\n" + s + "\n" + e + "\n~~~\n", -1, -1, false},
		"two backticks open no fence":    {"``\n```\n" + s + "\n" + e + "\n```\n", -1, -1, false},
		"two tildes open no fence":       {"~~\n~~~\n" + s + "\n" + e + "\n~~~\n", -1, -1, false},
		"an inline end is prose":         {s + "\nsee " + e + " here\n" + e + "\n", 0, len(s + "\nsee " + e + " here\n"), true},
	} {
		start, end, ok := commandsIndex.region(tc.content)
		assert.Equal(t, tc.ok, ok, name)

		if tc.ok {
			assert.Equal(t, []int{tc.start, tc.end}, []int{start, end}, name)
		}
	}
}

// The ownership test is main's: the first start before the first end,
// wherever they sit.
func TestHasCommandsIndexMarkers(t *testing.T) {
	t.Parallel()

	var (
		s = commandsIndex.start
		e = commandsIndex.end
	)

	assert.True(t, commandsIndex.marked("Table: "+s+" "+e))
	assert.True(t, commandsIndex.marked("```\n"+s+"\n"+e+"\n"))
	assert.False(t, commandsIndex.marked(e+"\n"+s+"\n"+e+"\n"), "the first end precedes the start")
	assert.False(t, commandsIndex.marked(s+"\n"))
	assert.False(t, commandsIndex.marked(e+"\n"))
}

// A page that quotes the markers in a code fence keeps the example: the table
// goes between the real markers below it.
func TestSectionIndexMerge_KeepsQuotedMarkers(t *testing.T) {
	t.Parallel()

	example := "Wrap the table like this:\n\n```md\n" + commandsIndex.start + "\n" + commandsIndex.end + "\n```\n\n"
	page := "# Commands\n\n" + example + commandsIndex.start + "\n| old |\n" + commandsIndex.end + "\n"

	got, write := commandsIndex.merge(page, "| new |\n")

	require.True(t, write)
	assert.Equal(t, "# Commands\n\n"+example+commandsIndex.start+"\n| new |\n"+commandsIndex.end+"\n", got)
}

// Reordered markers are not a region: the page is preserved, not duplicated.
func TestSectionIndexMerge_ReorderedMarkersArePreserved(t *testing.T) {
	t.Parallel()

	page := "# Commands\n\nprose\n" + commandsIndex.end + "\n| old |\n" + commandsIndex.start + "\n"

	_, write := commandsIndex.merge(page, "| new |\n")

	assert.False(t, write)
}

// Prose quoting the start marker inline is not the region's start, so the
// prose between it and the real markers survives the splice.
func TestSectionIndexMerge_InlineQuotedStartIsProse(t *testing.T) {
	t.Parallel()

	prose := "# Commands\n\nThe table sits after " + commandsIndex.start + " below.\n\nKeep this.\n\n"
	page := prose + commandsIndex.start + "\n| old |\n" + commandsIndex.end + "\ntail\n"

	got, write := commandsIndex.merge(page, "| new |\n")

	require.True(t, write)
	assert.Equal(t, prose+commandsIndex.start+"\n| new |\n"+commandsIndex.end+"\ntail\n", got)
}

// A quoted example inside a longer fence keeps its markers, whatever a
// shorter fence inside it does.
func TestSectionIndexMerge_KeepsMarkersInANestedFence(t *testing.T) {
	t.Parallel()

	example := "# C\n````md\n```\n" + commandsIndex.start + "\nEXAMPLE\n" + commandsIndex.end + "\n```\n````\n"
	page := example + commandsIndex.start + "\n| old |\n" + commandsIndex.end + "\ntail\n"

	got, write := commandsIndex.merge(page, "| new |\n")

	require.True(t, write)
	assert.Equal(t, example+commandsIndex.start+"\n| new |\n"+commandsIndex.end+"\ntail\n", got)
}
