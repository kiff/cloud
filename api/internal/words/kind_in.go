package words

import "strings"

// KindIn is what a line by category is about, with the apps it's about in the
// sentence ("Read in Outlook"), and a change that takes something away called a
// delete. "" where a language doesn't have it yet: the line then reads the
// category's own words, with the apps after them (cardwords.CategoryWords).
// Every %s is one or more apps' names, as their people know them.
func (w *Words) KindIn(category, act string, apps []string) string {
	k := kindsOf(w)
	if act != "" {
		category = act
	}
	if len(apps) == 0 {
		if act == "delete" {
			return k.deleteAny
		}
		return ""
	}
	form := map[string]string{"read": k.read, "change": k.change, "delete": k.delete, "send": k.send, "data_out": k.dataOut, "money": k.money}[category]
	if form == "" {
		return ""
	}
	return strings.Replace(form, "%s", strings.Join(apps, ", "), 1)
}

// kindsOf is w's words, a regional variant's own or its base's.
func kindsOf(w *Words) kindIn {
	if k, ok := kindsIn[w]; ok {
		return k
	}
	for v, base := range variantBase {
		if Of(v) == w {
			if k, ok := kindsInLang[v]; ok {
				return k
			}
			return kindsIn[catalogs[base]]
		}
	}
	for v, k := range kindsInLang {
		if Of(v) == w {
			return k
		}
	}
	return kindIn{}
}

type kindIn struct {
	read, change, delete, deleteAny, send, dataOut, money string
}

var kindsIn = map[*Words]kindIn{
	&en: {read: "Read in %s", change: "Add or change something in %s", delete: "Delete something in %s", deleteAny: "Delete something",
		send: "Send with %s", dataOut: "Share something, or invite someone or let them in, with %s", money: "Move money with %s"},
	&de: {read: "In %s lesen", change: "In %s etwas hinzufügen oder ändern", delete: "In %s etwas löschen", deleteAny: "Etwas löschen",
		send: "Mit %s senden", dataOut: "Mit %s etwas teilen, jemanden einladen oder Zugang geben", money: "Mit %s Geld bewegen"},
	&es: {read: "Leer en %s", change: "Añadir o cambiar algo en %s", delete: "Borrar algo en %s", deleteAny: "Borrar algo",
		send: "Enviar con %s", dataOut: "Compartir algo, o invitar o dar acceso a alguien, con %s", money: "Mover dinero con %s"},
	&fr: {read: "Lire dans %s", change: "Ajouter ou modifier quelque chose dans %s", delete: "Supprimer quelque chose dans %s", deleteAny: "Supprimer quelque chose",
		send: "Envoyer avec %s", dataOut: "Partager quelque chose, ou inviter quelqu'un ou lui donner accès, avec %s", money: "Déplacer de l'argent avec %s"},
	&it: {read: "Leggere in %s", change: "Aggiungere o modificare qualcosa in %s", delete: "Eliminare qualcosa in %s", deleteAny: "Eliminare qualcosa",
		send: "Inviare con %s", dataOut: "Condividere qualcosa, o invitare o dare accesso a qualcuno, con %s", money: "Spostare denaro con %s"},
	&nl: {read: "Lezen in %s", change: "Iets toevoegen of wijzigen in %s", delete: "Iets verwijderen in %s", deleteAny: "Iets verwijderen",
		send: "Versturen met %s", dataOut: "Iets delen, of iemand uitnodigen of toegang geven, met %s", money: "Geld verplaatsen met %s"},
	&pl: {read: "Odczyt: %s", change: "Dodawanie lub zmiana: %s", delete: "Usuwanie: %s", deleteAny: "Usuwanie czegoś",
		send: "Wysyłanie: %s", dataOut: "Udostępnianie, zapraszanie lub dawanie dostępu: %s", money: "Przesyłanie pieniędzy: %s"},
	&pt: {read: "Ler em %s", change: "Acrescentar ou alterar algo em %s", delete: "Eliminar algo em %s", deleteAny: "Eliminar algo",
		send: "Enviar com %s", dataOut: "Partilhar algo, ou convidar ou dar acesso a alguém, com %s", money: "Movimentar dinheiro com %s"},
}

// kindsInLang are the languages beyond the eight.
var kindsInLang = map[Lang]kindIn{
	"pt-BR": {read: "Ler no %s", change: "Adicionar ou alterar algo no %s", delete: "Excluir algo no %s", deleteAny: "Excluir algo",
		send: "Enviar com %s", dataOut: "Compartilhar algo, ou convidar ou dar acesso a alguém, com %s", money: "Movimentar dinheiro com %s"},
}
