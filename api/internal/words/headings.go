package words

// GroupHeading is a group of a Card's lines as the heading over them, or "" for a group KIFF doesn't know: the words each line
// ends on, as a line of their own ("goes ahead", "Goes ahead"). The apps' own headings are these same words.
func (w *Words) GroupHeading(group string) string {
	return capitalised(map[string]string{"goes_ahead": w.GroupGoesAhead, "asks_first": w.GroupAsksFirst, "hands_to_you": w.GroupHandsToYou, "cant": w.GroupCant}[group])
}
