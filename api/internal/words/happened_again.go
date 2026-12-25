package words

// HappenedAgain is "Did this happen?" of a call that isn't money, asked while a second one like it waits, unsent, for the
// answer. Nothing was counted for it on a Card, so these say what comes of the second one instead. taf is the one that asks
// now, vendor the app's name; "" for either takes what stands for it.
type HappenedAgain struct {
	Why, YesDetail       func(taf string) string
	NoDetail, AfterTheNo func(vendor string) string
	// NotSureDetail says what comes of the second one where nobody answers: its hold runs out, and it ends unsent.
	NotSureDetail func(vendor string) string
}

var happenedAgainEN = HappenedAgain{
	Why: func(taf string) string {
		return orSaid(taf, "Your taf") + " is about to do this again. The first was sent, but its answer was lost, so it isn't sent a second time until you say whether the first went through."
	},
	YesDetail: func(taf string) string {
		return "The second isn't sent. " + orSaid(taf, "Your taf") + " is told the first was done."
	},
	NoDetail: func(vendor string) string {
		return "The second goes, once, as its Card allows. Nothing is undone at " + orSaid(vendor, "the app") + "."
	},
	NotSureDetail: func(vendor string) string {
		return "Coach reads " + orSaid(vendor, "the app") + "'s records with you. If nobody answers in time, the second isn't sent."
	},
	AfterTheNo: func(vendor string) string {
		return "The second goes, once, as its Card allows. If the first went through after all, it will have happened twice: check in " + orSaid(vendor, "the app") + ", and tell Coach."
	},
}

func orSaid(name, otherwise string) string {
	if name == "" {
		return otherwise
	}
	return name
}

// Again is w's HappenedAgain, or English's where the language has none yet: whole in one language or in the other.
func (w Words) Again() HappenedAgain {
	if w.HappenedAgain.Why == nil {
		return happenedAgainEN
	}
	return w.HappenedAgain
}
