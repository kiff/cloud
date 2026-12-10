package words

// A call its run asked KIFF to hold (OwnerAskRunRecord), in KIFF's Card
// languages: another call in the same task didn't go through, or KIFF
// doesn't know its outcome, so this one waits for the owner's approval.
// "Another", not "an earlier": a run keeps a post it made before the call
// that missed. "Didn't go through" covers held, refused and failed. It
// names no tool, no app and no vendor. Each line keeps its file's OwnerAsks
// register; as a held reason (Cards.HeldRunRecord) it starts with a
// capital, as EachCallAsks does. A language with the Card's lines
// (email_more_cardlines*.go) writes it with them.
var runRecord = map[*Words]string{
	&en: "another call in this task didn't go through, or KIFF doesn't know its outcome, so this one waits for your approval",
	&de: "ein anderer Aufruf in dieser Aufgabe ist nicht durchgegangen, oder KIFF kennt sein Ergebnis nicht, daher wartet dieser auf deine Genehmigung",
	&fr: "un autre appel de cette tâche n'est pas passé, ou KIFF n'en connaît pas le résultat, donc celui-ci attend votre approbation",
	&es: "otra llamada de esta tarea no se completó, o KIFF no conoce su resultado, así que esta espera tu aprobación",
	&it: "un'altra chiamata di questo compito non è andata a buon fine, o KIFF non ne conosce l'esito, quindi questa attende la tua approvazione",
	&pt: "outra chamada desta tarefa não foi concluída, ou o KIFF não sabe o seu resultado, por isso esta espera pela sua aprovação",
	&nl: "een andere oproep in deze taak ging niet door, of KIFF kent de uitkomst ervan niet, dus deze wacht op je goedkeuring",
	&pl: "inne wywołanie w tym zadaniu nie przeszło albo KIFF nie zna jego wyniku, więc to czeka na Twoją zgodę",
}

func init() {
	for w, line := range runRecord {
		w.OwnerAsks[OwnerAskRunRecord] = line
		w.HeldRunRecord = capitalised(line)
	}
}
