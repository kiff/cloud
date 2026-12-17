package words

// Coach's held version_install, in KIFF's Card languages: why it waits for the
// owner. A Card asks at every install (a count of 0), so the generic count line
// would read "Each call asks you first", which sounds like the taf asking on
// each of its own calls. This says what the approval is for: a new version goes
// live only once the owner approves it. It names no tool and no taf. As a held
// reason it starts with a capital, as EachCallAsks does, and keeps each
// language's register for the Card's other lines. It's a method, not a Cards
// field, so a language without it keeps its Card lines whole and says
// EachCallAsks (handlers.heldReason).
var heldInstall = map[*Words]string{
	&en: "A new version goes live only once you approve it",
	&de: "Eine neue Version geht erst live, wenn du sie genehmigst",
	&fr: "Une nouvelle version n'entre en service qu'une fois que vous l'approuvez",
	&es: "Una versión nueva solo se activa cuando la apruebas",
	&it: "Una nuova versione entra in funzione solo dopo che la approvi",
	&pt: "Uma versão nova só entra em funcionamento depois de a aprovar",
	&nl: "Een nieuwe versie gaat pas live zodra je hem goedkeurt",
	&pl: "Nowa wersja zaczyna działać dopiero wtedy, gdy ją zatwierdzisz",
}

// heldInstallVariant is a regional variant's own line, where it reads
// differently from its base's (pt-BR's "você").
var heldInstallVariant = map[Lang]string{
	"pt-BR": "Uma versão nova só entra em funcionamento depois que você a aprovar",
}

// HeldInstall is w's held reason for Coach's version_install, or "" when w
// has none yet. A regional variant (pt-BR) is its own copy of its base's
// words, so it's found by the copy Of returns: its own line, else its base's.
func (w *Words) HeldInstall() string {
	if line, ok := heldInstall[w]; ok {
		return line
	}
	for v, base := range variantBase {
		if Of(v) == w {
			if line := heldInstallVariant[v]; line != "" {
				return line
			}
			return heldInstall[catalogs[base]]
		}
	}
	return ""
}
