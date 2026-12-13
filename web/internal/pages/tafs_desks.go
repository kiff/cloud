package pages

import "github.com/a-h/templ"

// The three desks KIFF runs on tafs: one page each at /tafs/desks/<desk>,
// in /tafs's own look. Each says only what that desk does today: Support
// drafts each answer from its notes and a person sends it; Refunds and
// Growth say first that they're coming, not running, and how they'll work.
// In /tafs's eight languages.

// TafsDeskSlugs are the desks, in the order the pages link them.
var TafsDeskSlugs = []string{"support", "refunds", "growth"}

// tafsDesk is one desk's page words.
type tafsDesk struct {
	// Word is the giant word, Lead the line under it, Card the name on its
	// card of what it may do.
	Word, Lead, Card string
	// Own are what it does on its own (✓), Waits what waits for a person
	// (?), Steps its day in three steps.
	Own, Waits [2]string
	Steps      [3]string
}

// tafsDesks is the desk pages' words in one language.
type tafsDesks struct {
	// RunsOn is the kicker over every desk, CardMay the card's note, CTA
	// the call to action (to /tafs/download).
	RunsOn, CardMay, CTA string
	Desk                 map[string]tafsDesk
}

var tafsDeskWords = map[string]tafsDesks{
	"en": {RunsOn: "KIFF runs on tafs", CardMay: "what it may do", CTA: "Get tafs", Desk: map[string]tafsDesk{
		"support": {Word: "Support", Lead: "KIFF's own support mail goes to a taf first. It drafts an answer to questions about tafs and KIFF from its notes, and a person at KIFF reads it and sends it.", Card: "KIFF support",
			Own: [2]string{"Draft answers about tafs and KIFF from its notes", "Take at most 3 messages a day from each address"}, Waits: [2]string{"Every answer, until a person at KIFF sends it", "Mail from a sender who hasn't proven their address"},
			Steps: [3]string{"A message reaches KIFF's support address.", "The taf drafts an answer from its notes, for the sender only.", "A person at KIFF sends it, as written or edited. Nothing goes out on its own."}},
		"refunds": {Word: "Refunds", Lead: "Coming next, not running yet. A taf will propose each refund of a credit pack bought on kiff.dev, naming the order, and nothing is refunded until a person at KIFF approves it on a phone.", Card: "KIFF refunds",
			Own: [2]string{"Find the order a refund request is about", "Answer a store purchase with the store's own refund link"}, Waits: [2]string{"Every refund, for exactly the amount it names", "A dispute, which goes to a person"},
			Steps: [3]string{"A customer asks for a refund of a pack bought on kiff.dev.", "The taf proposes the refund and names the order.", "A person at KIFF approves it on a phone, and only then is that amount refunded."}},
		"growth": {Word: "Growth", Lead: "Coming next, not running yet. Taf by taf: the morning's numbers, companies that fit, a post drafted from KIFF's own work, and what customers say. Read and draft only. Nothing goes out without a person at KIFF.", Card: "KIFF growth",
			Own: [2]string{"Read the morning's numbers: installs, sign-ups, paid plans and first jobs", "Draft a post a day from KIFF's own work"}, Waits: [2]string{"Publishing anything", "Writing to anyone"},
			Steps: [3]string{"At 08:30, Paris time, the numbers arrive in one message.", "Companies that fit and a drafted post wait for a person at KIFF.", "KIFF publishes what it chooses. Nothing goes out on its own."}},
	}},
	"de": {RunsOn: "KIFF läuft auf tafs", CardMay: "was er darf", CTA: "Hol dir tafs", Desk: map[string]tafsDesk{
		"support": {Word: "Support", Lead: "KIFFs eigene Support-Mail geht zuerst an einen taf. Er entwirft aus seinen Notizen eine Antwort auf Fragen zu tafs und KIFF, und ein Mensch bei KIFF liest sie und schickt sie ab.", Card: "KIFF-Support",
			Own: [2]string{"Antworten zu tafs und KIFF aus seinen Notizen entwerfen", "Höchstens 3 Nachrichten am Tag von jeder Adresse bearbeiten"}, Waits: [2]string{"Jede Antwort, bis ein Mensch bei KIFF sie abschickt", "Mail von Absendern, die ihre Adresse nicht nachgewiesen haben"},
			Steps: [3]string{"Eine Nachricht erreicht KIFFs Support-Adresse.", "Der taf entwirft aus seinen Notizen eine Antwort, nur für den Absender.", "Ein Mensch bei KIFF schickt sie ab, so wie sie ist oder bearbeitet. Nichts geht von selbst hinaus."}},
		"refunds": {Word: "Erstattungen", Lead: "Kommt als Nächstes, läuft noch nicht. Ein taf wird jede Erstattung eines auf kiff.dev gekauften Credit-Pakets vorschlagen und die Bestellung nennen, und nichts wird erstattet, bevor ein Mensch bei KIFF es auf einem Handy freigibt.", Card: "KIFF-Erstattungen",
			Own: [2]string{"Die Bestellung finden, um die es bei einer Erstattungsanfrage geht", "Einen Store-Kauf mit dem Erstattungslink des Stores beantworten"}, Waits: [2]string{"Jede Erstattung, genau über den genannten Betrag", "Einen Streitfall, der an einen Menschen geht"},
			Steps: [3]string{"Ein Kunde bittet um die Erstattung eines auf kiff.dev gekauften Pakets.", "Der taf schlägt die Erstattung vor und nennt die Bestellung.", "Ein Mensch bei KIFF gibt sie auf einem Handy frei, und erst dann wird genau dieser Betrag erstattet."}},
		"growth": {Word: "Wachstum", Lead: "Kommt als Nächstes, läuft noch nicht. Taf für taf: die Zahlen des Morgens, passende Unternehmen, ein Beitrag aus KIFFs eigener Arbeit und was Kunden sagen. Nur lesen und entwerfen. Nichts geht ohne einen Menschen bei KIFF hinaus.", Card: "KIFF-Wachstum",
			Own: [2]string{"Die Zahlen des Morgens lesen: Installationen, Anmeldungen, bezahlte Pläne und erste Aufgaben", "Einen Beitrag pro Tag aus KIFFs eigener Arbeit entwerfen"}, Waits: [2]string{"Etwas veröffentlichen", "Jemandem schreiben"},
			Steps: [3]string{"Um 08:30 Uhr Pariser Zeit kommen die Zahlen in einer Nachricht.", "Passende Unternehmen und ein entworfener Beitrag warten auf einen Menschen bei KIFF.", "KIFF veröffentlicht, was es auswählt. Nichts geht von selbst hinaus."}},
	}},
	"es": {RunsOn: "KIFF funciona con tafs", CardMay: "lo que puede hacer", CTA: "Consigue tafs", Desk: map[string]tafsDesk{
		"support": {Word: "Soporte", Lead: "El correo de soporte de KIFF llega primero a un taf. Redacta a partir de sus notas una respuesta a las preguntas sobre tafs y KIFF, y una persona de KIFF la lee y la envía.", Card: "Soporte de KIFF",
			Own: [2]string{"Redactar respuestas sobre tafs y KIFF a partir de sus notas", "Atender como mucho 3 mensajes al día de cada dirección"}, Waits: [2]string{"Cada respuesta, hasta que una persona de KIFF la envía", "El correo de un remitente que no ha demostrado su dirección"},
			Steps: [3]string{"Un mensaje llega a la dirección de soporte de KIFF.", "El taf redacta una respuesta a partir de sus notas, solo para el remitente.", "Una persona de KIFF la envía, tal cual o editada. Nada sale por sí solo."}},
		"refunds": {Word: "Reembolsos", Lead: "Próximamente, aún no en marcha. Un taf propondrá cada reembolso de un paquete de créditos comprado en kiff.dev, nombrando el pedido, y nada se reembolsa hasta que una persona de KIFF lo aprueba en un teléfono.", Card: "Reembolsos de KIFF",
			Own: [2]string{"Encontrar el pedido al que se refiere una solicitud de reembolso", "Responder a una compra en la tienda con el enlace de reembolso de la propia tienda"}, Waits: [2]string{"Cada reembolso, por el importe exacto que indica", "Una disputa, que pasa a una persona"},
			Steps: [3]string{"Un cliente pide el reembolso de un paquete comprado en kiff.dev.", "El taf propone el reembolso y nombra el pedido.", "Una persona de KIFF lo aprueba en un teléfono, y solo entonces se reembolsa ese importe."}},
		"growth": {Word: "Crecimiento", Lead: "Próximamente, aún no en marcha. Taf a taf: las cifras de la mañana, empresas que encajan, una publicación redactada a partir del trabajo de KIFF y lo que dicen los clientes. Solo leer y redactar. Nada sale sin una persona de KIFF.", Card: "Crecimiento de KIFF",
			Own: [2]string{"Leer las cifras de la mañana: instalaciones, registros, planes de pago y primeras tareas", "Redactar una publicación al día a partir del trabajo de KIFF"}, Waits: [2]string{"Publicar cualquier cosa", "Escribir a nadie"},
			Steps: [3]string{"A las 08:30, hora de París, llegan las cifras en un mensaje.", "Las empresas que encajan y una publicación redactada esperan a una persona de KIFF.", "KIFF publica lo que elige. Nada sale por sí solo."}},
	}},
	"fr": {RunsOn: "KIFF tourne sur tafs", CardMay: "ce qu'il peut faire", CTA: "Obtenir tafs", Desk: map[string]tafsDesk{
		"support": {Word: "Support", Lead: "Les mails envoyés au support de KIFF arrivent d'abord à un taf. Il rédige à partir de ses notes une réponse aux questions sur tafs et KIFF, et une personne chez KIFF la relit et l'envoie.", Card: "Support KIFF",
			Own: [2]string{"Rédiger des réponses sur tafs et KIFF à partir de ses notes", "Traiter au plus 3 messages par jour de chaque adresse"}, Waits: [2]string{"Chaque réponse, jusqu'à ce qu'une personne chez KIFF l'envoie", "Le mail d'un expéditeur qui n'a pas prouvé son adresse"},
			Steps: [3]string{"Un message arrive à l'adresse du support de KIFF.", "Le taf rédige une réponse à partir de ses notes, pour l'expéditeur seulement.", "Une personne chez KIFF l'envoie, telle quelle ou modifiée. Rien ne sort tout seul."}},
		"refunds": {Word: "Remboursements", Lead: "Prochainement, pas encore en service. Un taf proposera chaque remboursement d'un pack de crédits acheté sur kiff.dev, en nommant la commande, et rien n'est remboursé avant qu'une personne chez KIFF l'approuve sur un téléphone.", Card: "Remboursements KIFF",
			Own: [2]string{"Trouver la commande visée par une demande de remboursement", "Répondre à un achat en store avec le lien de remboursement du store"}, Waits: [2]string{"Chaque remboursement, du montant exact qu'il indique", "Un litige, confié à une personne"},
			Steps: [3]string{"Un client demande le remboursement d'un pack acheté sur kiff.dev.", "Le taf propose le remboursement et nomme la commande.", "Une personne chez KIFF l'approuve sur un téléphone, et seulement alors ce montant est remboursé."}},
		"growth": {Word: "Croissance", Lead: "Prochainement, pas encore en service. Taf par taf : les chiffres du matin, les entreprises qui correspondent, un post rédigé à partir du travail de KIFF, et ce que disent les clients. Lecture et brouillons seulement. Rien ne sort sans une personne chez KIFF.", Card: "Croissance KIFF",
			Own: [2]string{"Lire les chiffres du matin : installations, inscriptions, abonnements payants et premières tâches", "Rédiger un post par jour à partir du travail de KIFF"}, Waits: [2]string{"Publier quoi que ce soit", "Écrire à qui que ce soit"},
			Steps: [3]string{"À 08 h 30, heure de Paris, les chiffres arrivent en un message.", "Les entreprises qui correspondent et un post rédigé attendent une personne chez KIFF.", "KIFF publie ce qu'il choisit. Rien ne sort tout seul."}},
	}},
	"it": {RunsOn: "KIFF funziona con tafs", CardMay: "cosa può fare", CTA: "Scarica tafs", Desk: map[string]tafsDesk{
		"support": {Word: "Supporto", Lead: "La posta di supporto di KIFF arriva prima a un taf. Dalle sue note scrive una bozza di risposta alle domande su tafs e KIFF, e una persona di KIFF la legge e la invia.", Card: "Supporto KIFF",
			Own: [2]string{"Scrivere bozze di risposta su tafs e KIFF dalle sue note", "Gestire al massimo 3 messaggi al giorno da ogni indirizzo"}, Waits: [2]string{"Ogni risposta, finché una persona di KIFF non la invia", "La posta di un mittente che non ha dimostrato il proprio indirizzo"},
			Steps: [3]string{"Un messaggio arriva all'indirizzo di supporto di KIFF.", "Il taf scrive una bozza di risposta dalle sue note, solo per il mittente.", "Una persona di KIFF la invia, così com'è o modificata. Niente parte da solo."}},
		"refunds": {Word: "Rimborsi", Lead: "In arrivo, non ancora attivo. Un taf proporrà ogni rimborso di un pacchetto di crediti acquistato su kiff.dev, indicando l'ordine, e nulla viene rimborsato finché una persona di KIFF non lo approva su un telefono.", Card: "Rimborsi KIFF",
			Own: [2]string{"Trovare l'ordine a cui si riferisce una richiesta di rimborso", "Rispondere a un acquisto in uno store con il link di rimborso dello store stesso"}, Waits: [2]string{"Ogni rimborso, per l'importo esatto indicato", "Una contestazione, che passa a una persona"},
			Steps: [3]string{"Un cliente chiede il rimborso di un pacchetto acquistato su kiff.dev.", "Il taf propone il rimborso e indica l'ordine.", "Una persona di KIFF lo approva su un telefono, e solo allora quell'importo viene rimborsato."}},
		"growth": {Word: "Crescita", Lead: "In arrivo, non ancora attivo. Taf dopo taf: i numeri del mattino, le aziende adatte, un post scritto dal lavoro di KIFF e ciò che dicono i clienti. Solo lettura e bozze. Nulla esce senza una persona di KIFF.", Card: "Crescita KIFF",
			Own: [2]string{"Leggere i numeri del mattino: installazioni, iscrizioni, piani a pagamento e primi lavori", "Scrivere la bozza di un post al giorno dal lavoro di KIFF"}, Waits: [2]string{"Pubblicare qualsiasi cosa", "Scrivere a chiunque"},
			Steps: [3]string{"Alle 08:30, ora di Parigi, i numeri arrivano in un messaggio.", "Le aziende adatte e un post in bozza aspettano una persona di KIFF.", "KIFF pubblica ciò che sceglie. Nulla esce da solo."}},
	}},
	"nl": {RunsOn: "KIFF draait op tafs", CardMay: "wat het mag", CTA: "Download tafs", Desk: map[string]tafsDesk{
		"support": {Word: "Support", Lead: "De supportmail van KIFF komt eerst bij een taf. Het stelt vanuit zijn notities een antwoord op vragen over tafs en KIFF op, en iemand van KIFF leest het en verstuurt het.", Card: "KIFF-support",
			Own: [2]string{"Antwoorden over tafs en KIFF opstellen vanuit zijn notities", "Hoogstens 3 berichten per dag van elk adres behandelen"}, Waits: [2]string{"Elk antwoord, tot iemand van KIFF het verstuurt", "Mail van een afzender die zijn adres niet heeft bewezen"},
			Steps: [3]string{"Een bericht komt aan op het supportadres van KIFF.", "Het taf stelt vanuit zijn notities een antwoord op, alleen voor de afzender.", "Iemand van KIFF verstuurt het, zoals het is of bewerkt. Niets gaat vanzelf de deur uit."}},
		"refunds": {Word: "Terugbetalingen", Lead: "Komt binnenkort, draait nog niet. Een taf zal elke terugbetaling van een op kiff.dev gekocht creditpakket voorstellen, met de bestelling erbij, en er wordt niets terugbetaald voordat iemand van KIFF het op een telefoon goedkeurt.", Card: "KIFF-terugbetalingen",
			Own: [2]string{"De bestelling vinden waar een terugbetalingsverzoek over gaat", "Een aankoop in een store beantwoorden met de terugbetalingslink van die store"}, Waits: [2]string{"Elke terugbetaling, voor precies het genoemde bedrag", "Een geschil, dat naar een mens gaat"},
			Steps: [3]string{"Een klant vraagt om terugbetaling van een op kiff.dev gekocht pakket.", "Het taf stelt de terugbetaling voor en noemt de bestelling.", "Iemand van KIFF keurt het goed op een telefoon, en pas dan wordt dat bedrag terugbetaald."}},
		"growth": {Word: "Groei", Lead: "Komt binnenkort, draait nog niet. Taf voor taf: de cijfers van de ochtend, bedrijven die passen, een bericht opgesteld vanuit het eigen werk van KIFF, en wat klanten zeggen. Alleen lezen en opstellen. Niets gaat de deur uit zonder iemand van KIFF.", Card: "KIFF-groei",
			Own: [2]string{"De cijfers van de ochtend lezen: installaties, aanmeldingen, betaalde abonnementen en eerste taken", "Elke dag een bericht opstellen vanuit het eigen werk van KIFF"}, Waits: [2]string{"Iets publiceren", "Iemand schrijven"},
			Steps: [3]string{"Om 08:30 uur Parijse tijd komen de cijfers in één bericht.", "Bedrijven die passen en een opgesteld bericht wachten op iemand van KIFF.", "KIFF publiceert wat het kiest. Niets gaat vanzelf de deur uit."}},
	}},
	"pl": {RunsOn: "KIFF działa na tafs", CardMay: "co może robić", CTA: "Pobierz tafs", Desk: map[string]tafsDesk{
		"support": {Word: "Wsparcie", Lead: "Poczta wsparcia KIFF trafia najpierw do tafa. Na podstawie swoich notatek przygotowuje odpowiedź na pytania o tafs i KIFF, a osoba z KIFF ją czyta i wysyła.", Card: "Wsparcie KIFF",
			Own: [2]string{"Przygotowywać odpowiedzi o tafs i KIFF na podstawie notatek", "Obsługiwać najwyżej 3 wiadomości dziennie z każdego adresu"}, Waits: [2]string{"Każda odpowiedź, dopóki osoba z KIFF jej nie wyśle", "Poczta od nadawcy, który nie potwierdził swojego adresu"},
			Steps: [3]string{"Wiadomość trafia na adres wsparcia KIFF.", "Taf przygotowuje odpowiedź na podstawie notatek, tylko dla nadawcy.", "Osoba z KIFF ją wysyła, w tej postaci albo po poprawkach. Nic nie wychodzi samo."}},
		"refunds": {Word: "Zwroty", Lead: "Wkrótce, jeszcze nie działa. Taf będzie proponował każdy zwrot za pakiet kredytów kupiony na kiff.dev, podając zamówienie, a nic nie zostanie zwrócone, dopóki osoba z KIFF nie zatwierdzi tego na telefonie.", Card: "Zwroty KIFF",
			Own: [2]string{"Znaleźć zamówienie, którego dotyczy prośba o zwrot", "Odpowiedzieć na zakup w sklepie linkiem do zwrotu tego sklepu"}, Waits: [2]string{"Każdy zwrot, dokładnie na podaną kwotę", "Spór, który trafia do człowieka"},
			Steps: [3]string{"Klient prosi o zwrot za pakiet kupiony na kiff.dev.", "Taf proponuje zwrot i podaje zamówienie.", "Osoba z KIFF zatwierdza go na telefonie i dopiero wtedy ta kwota zostaje zwrócona."}},
		"growth": {Word: "Wzrost", Lead: "Wkrótce, jeszcze nie działa. Taf po tafie: poranne liczby, pasujące firmy, post przygotowany z pracy KIFF i to, co mówią klienci. Tylko czytanie i szkice. Nic nie wychodzi bez osoby z KIFF.", Card: "Wzrost KIFF",
			Own: [2]string{"Czytać poranne liczby: instalacje, rejestracje, płatne plany i pierwsze zadania", "Przygotowywać jeden post dziennie z pracy KIFF"}, Waits: [2]string{"Publikowanie czegokolwiek", "Pisanie do kogokolwiek"},
			Steps: [3]string{"O 08:30 czasu paryskiego liczby przychodzą w jednej wiadomości.", "Pasujące firmy i przygotowany post czekają na osobę z KIFF.", "KIFF publikuje to, co wybierze. Nic nie wychodzi samo."}},
	}},
	"pt": {RunsOn: "A KIFF funciona com tafs", CardMay: "o que pode fazer", CTA: "Obter tafs", Desk: map[string]tafsDesk{
		"support": {Word: "Suporte", Lead: "O email de suporte da KIFF chega primeiro a um taf. Redige a partir das suas notas uma resposta a perguntas sobre o tafs e a KIFF, e uma pessoa da KIFF lê-a e envia-a.", Card: "Suporte KIFF",
			Own: [2]string{"Redigir respostas sobre o tafs e a KIFF a partir das suas notas", "Tratar no máximo 3 mensagens por dia de cada endereço"}, Waits: [2]string{"Cada resposta, até uma pessoa da KIFF a enviar", "Email de um remetente que não provou o seu endereço"},
			Steps: [3]string{"Uma mensagem chega ao endereço de suporte da KIFF.", "O taf redige uma resposta a partir das suas notas, só para o remetente.", "Uma pessoa da KIFF envia-a, tal como está ou editada. Nada sai sozinho."}},
		"refunds": {Word: "Reembolsos", Lead: "Em breve, ainda não está a funcionar. Um taf vai propor cada reembolso de um pacote de créditos comprado em kiff.dev, indicando a encomenda, e nada é reembolsado até uma pessoa da KIFF o aprovar num telemóvel.", Card: "Reembolsos KIFF",
			Own: [2]string{"Encontrar a encomenda a que um pedido de reembolso se refere", "Responder a uma compra numa loja com a ligação de reembolso da própria loja"}, Waits: [2]string{"Cada reembolso, pelo montante exato que indica", "Uma disputa, que passa para uma pessoa"},
			Steps: [3]string{"Um cliente pede o reembolso de um pacote comprado em kiff.dev.", "O taf propõe o reembolso e indica a encomenda.", "Uma pessoa da KIFF aprova-o num telemóvel, e só então esse montante é reembolsado."}},
		"growth": {Word: "Crescimento", Lead: "Em breve, ainda não está a funcionar. Taf a taf: os números da manhã, as empresas que encaixam, uma publicação redigida a partir do trabalho da KIFF e o que dizem os clientes. Só ler e redigir. Nada sai sem uma pessoa da KIFF.", Card: "Crescimento KIFF",
			Own: [2]string{"Ler os números da manhã: instalações, registos, planos pagos e primeiras tarefas", "Redigir uma publicação por dia a partir do trabalho da KIFF"}, Waits: [2]string{"Publicar seja o que for", "Escrever a alguém"},
			Steps: [3]string{"Às 08:30, hora de Paris, os números chegam numa mensagem.", "As empresas que encaixam e uma publicação redigida esperam por uma pessoa da KIFF.", "A KIFF publica o que escolhe. Nada sai sozinho."}},
	}},
}

// desks is the desk pages' words in w's language.
func (w tafsWords) desks() tafsDesks { return tafsDeskWords[w.lang()] }

// TafsDeskEN is a desk's page in English, at /tafs/desks/<desk>.
func TafsDeskEN(slug string) templ.Component { return TafsDesk(tafsEN, slug) }

// TafsDeskFor is a desk's giant word and lead in lang, for the tests.
func TafsDeskFor(lang, slug string) ([2]string, bool) {
	d, ok := tafsDeskWords[lang].Desk[slug]
	return [2]string{d.Word, d.Lead}, ok
}
