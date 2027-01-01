package words

// Italian Activity lines (tu). The call is feminine.
func init() {
	why := func(w string) string {
		if w == "" {
			return ""
		}
		return ": " + w
	}
	it.Activity = Activity{
		ByYou: "da te", BySomeone: "da una persona dell'account",
		ByRole:      map[string]string{"admin": "da un amministratore", "editor": "da un editor", "approver": "da un approvatore", "owner": "dal proprietario"},
		ByOtherRole: func(string) string { return "da una persona dell'account" },

		WaitingForYou:  "Ti aspetta",
		NotSent:        "Non inviato",
		NotSentBecause: func(reason string) string { return "Non inviato · " + reason },
		ApprovedOnceBy: func(by string) string { return "Approvata una volta " + by },
		ExtraRoomBy:    func(by string) string { return "Margine extra concesso " + by },
		RefusedBy:      func(by string) string { return "Rifiutata " + by },

		AllowedByCard:    "Consentita dalla sua Card",
		ApprovedBy:       func(by string) string { return "Approvata " + by },
		ApprovedThenDone: func(by string) string { return "Approvata " + by + ", poi fatta" },
		DoneWithinCard:   "Fatto, entro la sua Card",
		ConnectionRefused: func(w string) string {
			return "Non inviato: il collegamento l'ha rifiutata prima dell'invio" + why(w) + ". Conta ancora per i limiti di oggi finché KIFF non può confermare che non è stato fatto nulla."
		},
		ConnectionRefusedNothingDone: func(w string) string {
			return "Non inviato: il collegamento l'ha rifiutata prima dell'invio" + why(w) + ". Non è stato fatto nulla, e non conta per i limiti di oggi."
		},
		AppRefusedNothingDone: func(w string) string {
			return "L'app l'ha rifiutata" + why(w) + ". Non è stato fatto nulla, e non conta per i limiti di oggi."
		},
		AppRefusedCounts: func(w string) string { return "L'app l'ha rifiutata, e conta ancora per i limiti di oggi" + why(w) },
		AppRefusedMoney:  "L'app l'ha rifiutata. Conta nel totale di oggi finché KIFF non può confermare che non si è mosso denaro.",
		AppRefusedOther:  "L'app l'ha rifiutata. Conta nel totale di oggi finché KIFF non può confermare che non è stato fatto nulla.",
		NotSentToTool: func(allowed, w string) string {
			return allowed + ", ma non è stato possibile inviarla: nulla è arrivato allo strumento" + why(w)
		},
		Sending: func(allowed string) string { return allowed + ", e inviata: in attesa della risposta dello strumento" },
		HandedToYou: func(allowed string) string {
			return allowed + ", e affidata a te: l'invio aspetta che tu lo invii dalla sua vista, oppure no"
		},
		HandedSent: func(allowed string) string { return allowed + ", e affidata a te: l'hai inviata dalla sua vista" },
		HandedNotSent: func(allowed string) string {
			return allowed + ", e affidata a te: non è stata inviata, quindi non è partito nulla"
		},
		PaySending: func(allowed string) string {
			return allowed + ", e inviata per il pagamento: in attesa che il negozio confermi l'ordine"
		},
		PayUnknown: func(allowed string) string {
			return allowed + ", e inviata per il pagamento, ma l'esito non è noto: la carta potrebbe essere stata addebitata, quindi controlla l'ordine nel negozio e la carta prima di pagare di nuovo"
		},
		ConnectionStopped:     "Il collegamento l'ha fermata a metà strada. Ciò che veniva prima può essere stato fatto, e niente di ciò che seguiva.",
		SiteRefused:           "Il sito ha respinto il browser, quindi tutto si è fermato lì. Al massimo il sito ha ricevuto l'indirizzo della pagina, e nient'altro. La chiamata conta ancora per i limiti di oggi finché KIFF non può confermare che non è andata oltre.",
		SiteRefusedNotCounted: "Il sito ha respinto il browser, quindi tutto si è fermato lì. Al massimo il sito ha ricevuto l'indirizzo della pagina, e nient'altro. La chiamata non conta per i limiti di oggi.",
		NotBought:             "Non acquistato: il negozio non ha confermato l'ordine.",
		AnswerLost: func(allowed string) string {
			return allowed + ", e inviata, ma la risposta dello strumento è andata persa: controlla i registri dello strumento stesso"
		},
		FoundAtVendor: func(allowed string) string {
			return allowed + ", e inviata. KIFF non sapeva com'era finita, quindi ha controllato i registri dello strumento stesso e l'ha trovata lì: è andata a buon fine"
		},
		NotRecorded: func(allowed string) string {
			return allowed + ", ma non è stato registrato se lo strumento l'ha fatto: controlla i registri dello strumento stesso"
		},
		ConnectionWhy: map[string]string{
			"halt_unknown":           "non ha potuto verificare se l'agente era bloccato",
			"halted":                 "l'agente o l'account è bloccato",
			"halted_before":          "la chiamata è stata approvata prima dell'ultimo blocco",
			"not_granted":            "il collegamento non include questa azione",
			"permit_invalid":         "il permesso di KIFF non corrispondeva alla chiamata",
			"permit_expired":         "il permesso di KIFF è scaduto prima che la chiamata partisse",
			"bad_arguments":          "non è stato possibile leggere gli argomenti della chiamata",
			"record_unavailable":     "non ha potuto tenere traccia della chiamata",
			"profile_not_applied":    "KIFF non ha ancora applicato le impostazioni approvate",
			"definition_invalid":     "l'azione indica un campo che l'app non accetta",
			"definition_unread":      "non ha potuto verificare l'azione con l'app",
			"operation_changed":      "l'app ha modificato questa azione da quando è stata approvata; il collegamento non invia nulla finché non viene ricollegato",
			"signed_out":             "l'app ha chiuso l'accesso; il collegamento non invia nulla finché non accedi di nuovo",
			"app_closed":             "questa app non è più offerta, quindi il suo collegamento è chiuso",
			"connection_unavailable": "il collegamento, o il suo account nell'app, non era utilizzabile in quel momento",
			"tool_not_served":        "questa azione non viene mai eseguita per questa app",
			"waits_for_key":          "questa azione richiede la chiave dell'app, che non è ancora stata aggiunta",
			"waits_for_approval":     "questa azione è stata aggiunta al collegamento e attende ancora la tua approvazione",
		},
	}
}
