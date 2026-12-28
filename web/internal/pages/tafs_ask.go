package pages

import (
	"strings"

	"github.com/a-h/templ"
)

// The questions as /tafs's last screen: after the sideways screens and
// before the footer, a giant word, five questions that open in place, and
// one call to action. Each answer is true of the app today, in the eight
// languages /tafs speaks.

// tafsAsk is the questions screen's words in one language.
type tafsAsk struct {
	// Word is the giant word, Lead the heading under it, Badge the round
	// sticker's ring and CTA the one call to action (to /tafs/download).
	Word, Lead, Badge, CTA string
	// QA are the five questions and their answers, in the order shown.
	QA [5][2]string
}

var tafsAsks = map[string]tafsAsk{
	"en": {
		Word: "Ask.", Lead: "Five questions people ask first, answered from what tafs does today.",
		Badge: "five questions · straight answers ·", CTA: "Get tafs",
		QA: [5][2]string{
			{"How can tafs help me?", "Tell Coach a job in a sentence. Coach sets up a taf that does that routine work in the apps you already use, such as email, customer replies, lead follow-up and scheduling, each within limits you set on its Card. With the tafs extension, a taf can also work in your own Chrome, only on the sites you allow, with every risky step approved on your phone. Anything outside those limits waits for your yes or is refused, as the Card says."},
			{"Can a taf buy things, and what keeps it safe?", "Paying starts closed on every Card, and only you can open it. Today it can buy only where a shop has a link to its payment page; at a shop with a cart it stops and pays nothing. Then a payment goes on its own only within the amounts its Card caps. Past them it waits for your yes on your phone, or it's refused, as the Card says. Deleting and sharing personal data start closed too."},
			{"Where would I use the watch?", "When a taf needs your yes, the watch tells you and opens the approval on your phone, where you answer it."},
			{"Which apps does it connect to?", "Email in Gmail and Outlook, and Google Calendar for meetings. You connect an app through its own sign-in, or a key you give once, and the AI never sees the passwords or keys your connected apps use."},
			{"Plans, top-ups and voice credits", "Solo is {solo} a month, Solo Plus {plus} and Solo Max {max}, VAT included. A pack of credits tops up any running Solo plan and never expires. Talking with a taf: Solo includes 10 minutes a month, Solo Plus 30 and Solo Max 120; past them, a call uses 20 credits a minute. Company is {seat} a seat a month, plus VAT."},
		},
	},
	"de": {
		Word: "Frag.", Lead: "Fünf Fragen, die zuerst gestellt werden, beantwortet mit dem, was tafs heute tut.",
		Badge: "fünf Fragen · klare Antworten ·", CTA: "Hol dir tafs",
		QA: [5][2]string{
			{"Wie kann mir tafs helfen?", "Sag Coach in einem Satz, welche Aufgabe ansteht. Coach richtet einen taf ein, der diese Routinearbeit in den Apps erledigt, die du schon nutzt, etwa E-Mail, Kundenantworten, das Nachfassen von Leads und Terminplanung, jeweils innerhalb der Grenzen, die du auf seiner Card festlegst. Mit der tafs-Erweiterung kann ein taf auch in deinem Chrome arbeiten, nur auf Websites, die du erlaubst. Jeden riskanten Schritt genehmigst du am Handy. Alles außerhalb dieser Grenzen wartet auf dein Ja oder wird abgelehnt, wie die Card es sagt."},
			{"Kann ein taf etwas kaufen, und was macht das sicher?", "Bezahlen ist auf jeder Card zuerst geschlossen, und nur du kannst es öffnen. Heute kann er nur dort kaufen, wo ein Shop einen Link zu seiner Bezahlseite hat; in einem Shop mit Warenkorb hält er an und bezahlt nichts. Danach läuft eine Zahlung nur innerhalb der Beträge, die ihre Card begrenzt, von selbst. Darüber wartet sie auf dein Ja auf dem Handy oder wird abgelehnt, wie es die Card sagt. Löschen und das Weitergeben personenbezogener Daten sind ebenfalls zuerst geschlossen."},
			{"Wofür nutze ich die Uhr?", "Wenn ein taf dein Ja braucht, sagt dir die Uhr Bescheid und öffnet die Freigabe auf deinem Handy, wo du antwortest."},
			{"Mit welchen Apps verbindet sich tafs?", "E-Mail in Gmail und Outlook, und Google Kalender für Termine. Du verbindest eine App über ihre eigene Anmeldung oder einen Schlüssel, den du einmal angibst, und die KI sieht nie die Passwörter oder Schlüssel deiner verbundenen Apps."},
			{"Pläne, Pakete und Sprachguthaben", "Solo kostet {solo} im Monat, Solo Plus {plus} und Solo Max {max}, inkl. MwSt. Ein Credit-Paket ergänzt jeden laufenden Solo-Plan und verfällt nie. Mit einem taf sprechen: Solo enthält 10 Minuten im Monat, Solo Plus 30 und Solo Max 120; darüber hinaus verbraucht ein Anruf 20 Credits pro Minute. Company kostet {seat} pro Platz und Monat, zzgl. MwSt."},
		},
	},
	"es": {
		Word: "Pregunta.", Lead: "Cinco preguntas que la gente hace primero, respondidas con lo que tafs hace hoy.",
		Badge: "cinco preguntas · respuestas claras ·", CTA: "Consigue tafs",
		QA: [5][2]string{
			{"¿Cómo me puede ayudar tafs?", "Dile a Coach una tarea en una frase. Coach prepara un taf que hace ese trabajo rutinario en las apps que ya usas, como el correo, las respuestas a clientes, el seguimiento de clientes potenciales y la agenda, cada uno dentro de los límites que fijas en su Card. Con la extensión de tafs, un taf también puede trabajar en tu propio Chrome, solo en los sitios que permites, con cada paso arriesgado aprobado en tu teléfono. Todo lo que queda fuera de esos límites espera tu sí o se rechaza, según diga la Card."},
			{"¿Puede un taf comprar cosas, y qué lo hace seguro?", "Pagar empieza cerrado en cada Card, y solo tú puedes abrirlo. Hoy solo puede comprar donde una tienda tiene un enlace a su página de pago; en una tienda con carrito se detiene y no paga nada. Después, un pago sale sin preguntarte solo dentro de los importes que limita su Card. Por encima, espera tu sí en el teléfono o se rechaza, como dice la Card. Borrar y compartir datos personales también empiezan cerrados."},
			{"¿Para qué usaría el reloj?", "Cuando un taf necesita tu sí, el reloj te avisa y abre la aprobación en tu teléfono, donde respondes."},
			{"¿Con qué apps se conecta?", "El correo en Gmail y Outlook, y Google Calendar para las reuniones. Conectas una app con su propio inicio de sesión, o con una clave que das una vez, y la IA nunca ve las contraseñas ni las claves que usan tus apps conectadas."},
			{"Planes, paquetes y créditos de voz", "Solo cuesta {solo} al mes, Solo Plus {plus} y Solo Max {max}, IVA incluido. Un paquete de créditos se suma a cualquier plan Solo activo y nunca caduca. Hablar con un taf: Solo incluye 10 minutos al mes, Solo Plus 30 y Solo Max 120; después, una llamada usa 20 créditos por minuto. Company cuesta {seat} por puesto al mes, más IVA."},
		},
	},
	"fr": {
		Word: "Demandez.", Lead: "Cinq questions qu'on pose d'abord, avec des réponses tirées de ce que fait tafs aujourd'hui.",
		Badge: "cinq questions · des réponses nettes ·", CTA: "Obtenir tafs",
		QA: [5][2]string{
			{"Comment tafs peut-il m'aider ?", "Décrivez une tâche à Coach en une phrase. Coach prépare un taf qui fait ce travail courant dans les apps que vous utilisez déjà, comme l'e-mail, les réponses aux clients, la relance des prospects et la planification, chacun dans les limites que vous fixez sur sa Card. Avec l'extension tafs, un taf peut aussi travailler dans votre Chrome, seulement sur les sites que vous autorisez, chaque étape risquée approuvée sur votre téléphone. Tout ce qui sort de ces limites attend votre accord ou est refusé, selon ce que dit la Card."},
			{"Un taf peut-il acheter, et qu'est-ce qui le rend sûr ?", "Le paiement est fermé au départ sur chaque Card, et il n'y a que vous qui puissiez l'ouvrir. Aujourd'hui, il ne peut acheter que là où une boutique a un lien vers sa page de paiement ; dans une boutique avec un panier, il s'arrête et ne paie rien. Ensuite, un paiement ne part tout seul que dans les montants que sa Card plafonne. Au-delà, il attend votre oui sur votre téléphone, ou il est refusé, comme le dit la Card. La suppression et le partage de données personnelles sont fermés au départ, eux aussi."},
			{"À quoi me sert la montre ?", "Quand un taf a besoin de votre accord, la montre vous prévient et ouvre la demande sur votre téléphone, où vous répondez."},
			{"À quelles apps tafs se connecte-t-il ?", "L'e-mail dans Gmail et Outlook, et Google Agenda pour les rendez-vous. Vous connectez une app par sa propre connexion, ou par une clé que vous donnez une fois, et l'IA ne voit jamais les mots de passe ni les clés de vos apps connectées."},
			{"Offres, packs et crédits de voix", "Solo coûte {solo} par mois, Solo Plus {plus} et Solo Max {max}, TVA comprise. Un pack de crédits s'ajoute à toute offre Solo en cours et n'expire jamais. Parler à un taf : Solo inclut 10 minutes par mois, Solo Plus 30 et Solo Max 120 ; au-delà, un appel utilise 20 crédits par minute. Company coûte {seat} par siège et par mois, plus TVA."},
		},
	},
	"it": {
		Word: "Chiedi.", Lead: "Cinque domande che si fanno per prime, con risposte basate su ciò che tafs fa oggi.",
		Badge: "cinque domande · risposte chiare ·", CTA: "Scarica tafs",
		QA: [5][2]string{
			{"Come può aiutarmi tafs?", "Descrivi a Coach un compito in una frase. Coach prepara un taf che svolge quel lavoro di routine nelle app che usi già, come email, risposte ai clienti, follow-up dei contatti e pianificazione, ciascuno entro i limiti che imposti sulla sua Card. Con l'estensione tafs, un taf può lavorare anche nel tuo Chrome, solo sui siti che consenti, con ogni passaggio rischioso approvato sul telefono. Tutto ciò che va oltre quei limiti aspetta il tuo sì o viene rifiutato, come dice la Card."},
			{"Un taf può comprare cose, e cosa lo rende sicuro?", "Pagare parte chiuso su ogni Card, e solo tu puoi aprirlo. Oggi può comprare solo dove un negozio ha un link alla sua pagina di pagamento; in un negozio con il carrello si ferma e non paga nulla. Poi un pagamento parte da sé soltanto entro gli importi che la sua Card limita. Oltre, aspetta il tuo sì sul telefono, o viene rifiutato, come dice la Card. Anche eliminare e condividere dati personali partono chiusi."},
			{"A cosa mi serve l'orologio?", "Quando un taf ha bisogno del tuo sì, l'orologio ti avvisa e apre l'approvazione sul telefono, dove rispondi."},
			{"A quali app si collega?", "L'email in Gmail e Outlook, e Google Calendar per gli appuntamenti. Colleghi un'app con il suo accesso, o con una chiave che dai una volta, e l'IA non vede mai le password o le chiavi delle tue app collegate."},
			{"Piani, pacchetti e crediti voce", "Solo costa {solo} al mese, Solo Plus {plus} e Solo Max {max}, IVA inclusa. Un pacchetto di crediti si aggiunge a qualsiasi piano Solo attivo e non scade mai. Parlare con un taf: Solo include 10 minuti al mese, Solo Plus 30 e Solo Max 120; oltre, una chiamata usa 20 crediti al minuto. Company costa {seat} a postazione al mese, più IVA."},
		},
	},
	"nl": {
		Word: "Vraag.", Lead: "Vijf vragen die mensen als eerste stellen, beantwoord met wat tafs vandaag doet.",
		Badge: "vijf vragen · duidelijke antwoorden ·", CTA: "Download tafs",
		QA: [5][2]string{
			{"Hoe kan tafs me helpen?", "Vertel Coach in één zin welke taak er is. Coach maakt een taf dat dat routinewerk doet in de apps die je al gebruikt, zoals e-mail, antwoorden aan klanten, opvolging van leads en planning, elk binnen de grenzen die je op zijn Card instelt. Met de tafs-extensie kan een taf ook in je eigen Chrome werken, alleen op de sites die je toestaat, met elke riskante stap goedgekeurd op je telefoon. Alles buiten die grenzen wacht op jouw ja of wordt geweigerd, zoals de Card zegt."},
			{"Kan een taf dingen kopen, en wat maakt dat veilig?", "Betalen staat op elke Card eerst dicht, en alleen jij kunt het openzetten. Vandaag kan het alleen kopen waar een winkel een link naar zijn betaalpagina heeft; in een winkel met een winkelwagen stopt het en betaalt het niets. Daarna gaat een betaling alleen vanzelf binnen de bedragen die de Card begrenst. Daarboven wacht ze op jouw ja op je telefoon, of wordt ze geweigerd, zoals de Card zegt. Verwijderen en persoonsgegevens delen staan ook eerst dicht."},
			{"Waarvoor gebruik ik het horloge?", "Als een taf jouw ja nodig heeft, laat het horloge het je weten en opent het de goedkeuring op je telefoon, waar je antwoordt."},
			{"Met welke apps maakt tafs verbinding?", "E-mail in Gmail en Outlook, en Google Agenda voor afspraken. Je koppelt een app via zijn eigen inlog, of met een sleutel die je één keer geeft, en de AI ziet nooit de wachtwoorden of sleutels van je gekoppelde apps."},
			{"Abonnementen, pakketten en spraaktegoed", "Solo kost {solo} per maand, Solo Plus {plus} en Solo Max {max}, inclusief btw. Een creditpakket vult elk lopend Solo-abonnement aan en verloopt nooit. Praten met een taf: Solo bevat 10 minuten per maand, Solo Plus 30 en Solo Max 120; daarna gebruikt een gesprek 20 credits per minuut. Company kost {seat} per plek per maand, plus btw."},
		},
	},
	"pl": {
		Word: "Zapytaj.", Lead: "Pięć pytań, które ludzie zadają najpierw, z odpowiedziami opartymi na tym, co tafs robi dziś.",
		Badge: "pięć pytań · jasne odpowiedzi ·", CTA: "Pobierz tafs",
		QA: [5][2]string{
			{"Jak tafs może mi pomóc?", "Opisz Coachowi zadanie jednym zdaniem. Coach przygotuje tafa, który wykonuje tę rutynową pracę w aplikacjach, których już używasz, takich jak e-mail, odpowiedzi dla klientów, kontakt z potencjalnymi klientami i planowanie, każdy w granicach ustawionych przez Ciebie na jego Card. Dzięki rozszerzeniu tafs taf może też pracować w Twoim Chrome, tylko na dozwolonych witrynach, a każdy ryzykowny krok zatwierdzasz na telefonie. Wszystko poza tymi granicami czeka na Twoje „tak” albo zostaje odrzucone, jak mówi Card."},
			{"Czy taf może coś kupić i co zapewnia bezpieczeństwo?", "Płacenie jest na każdej Card najpierw zamknięte i tylko Ty możesz je otworzyć. Dziś może kupować tylko tam, gdzie sklep ma link do swojej strony płatności; w sklepie z koszykiem zatrzymuje się i niczego nie płaci. Potem płatność przechodzi sama tylko w kwotach, które ogranicza jej Card. Powyżej czeka na Twoje „tak” na telefonie albo zostaje odrzucona, tak jak mówi Card. Usuwanie i udostępnianie danych osobowych też są najpierw zamknięte."},
			{"Do czego przyda mi się zegarek?", "Gdy taf potrzebuje Twojego „tak”, zegarek daje Ci znać i otwiera prośbę o zgodę na telefonie, gdzie odpowiadasz."},
			{"Z jakimi aplikacjami się łączy?", "Z pocztą w Gmailu i Outlooku oraz z Kalendarzem Google do spotkań. Aplikację łączysz przez jej własne logowanie albo klucz podany raz, a AI nigdy nie widzi haseł ani kluczy Twoich połączonych aplikacji."},
			{"Plany, pakiety i kredyty na rozmowy", "Solo kosztuje {solo} miesięcznie, Solo Plus {plus}, a Solo Max {max}, z VAT. Pakiet kredytów doładowuje każdy aktywny plan Solo i nigdy nie wygasa. Rozmowa z tafem: Solo obejmuje 10 minut miesięcznie, Solo Plus 30, a Solo Max 120; potem rozmowa zużywa 20 kredytów za minutę. Company kosztuje {seat} za stanowisko miesięcznie plus VAT."},
		},
	},
	"pt": {
		Word: "Pergunte.", Lead: "Cinco perguntas que as pessoas fazem primeiro, respondidas com o que o tafs faz hoje.",
		Badge: "cinco perguntas · respostas claras ·", CTA: "Instale o tafs",
		QA: [5][2]string{
			{"Como é que o tafs me pode ajudar?", "Diga ao Coach uma tarefa numa frase. O Coach prepara um taf que faz esse trabalho de rotina nas apps que já usa, como e-mail, respostas a clientes, seguimento de potenciais clientes e agendamento, cada um dentro dos limites que define no seu Card. Com a extensão tafs, um taf também pode trabalhar no seu próprio Chrome, só nos sites que permite, com cada passo arriscado aprovado no telemóvel. Tudo o que ficar fora desses limites espera pelo seu sim ou é recusado, como diz o Card."},
			{"Um taf pode comprar coisas, e o que o torna seguro?", "Pagar começa fechado em cada Card, e só pode ser aberto por si. Hoje só pode comprar onde uma loja tem um link para a sua página de pagamento; numa loja com carrinho, para e não paga nada. Depois, um pagamento só segue sozinho dentro dos montantes que o seu Card limita. Acima deles, espera pelo seu sim no telemóvel, ou é recusado, como diz o Card. Apagar e partilhar dados pessoais também começam fechados."},
			{"Para que serve o relógio?", "Quando um taf precisa do seu sim, o relógio avisa e abre a aprovação no telemóvel, onde responde."},
			{"A que apps se liga?", "Ao e-mail no Gmail e no Outlook, e ao Google Calendar para reuniões. Liga uma app através do próprio início de sessão dela, ou de uma chave que dá uma vez, e a IA nunca vê as palavras-passe nem as chaves das suas apps ligadas."},
			{"Planos, pacotes e créditos de voz", "O Solo custa {solo} por mês, o Solo Plus {plus} e o Solo Max {max}, com IVA incluído. Um pacote de créditos acrescenta-se a qualquer plano Solo ativo e nunca expira. Falar com um taf: o Solo inclui 10 minutos por mês, o Solo Plus 30 e o Solo Max 120; depois disso, uma chamada usa 20 créditos por minuto. O Company custa {seat} por lugar por mês, mais IVA."},
		},
	},
}

// ask is the questions screen in w's language, its prices filled in from
// the price table (tafs_cost.go, tafs_pricing.go) in the language's money.
func (w tafsWords) ask() tafsAsk { return tafsAskIn(w.lang()) }

// tafsAskIn is the questions screen in lang, with its prices filled in.
func tafsAskIn(lang string) tafsAsk {
	a := tafsAsks[lang]
	c := tafsCostWords{Lang: lang}
	// A price never breaks across lines: its space is a no-break space.
	price := func(cents int) string { return strings.ReplaceAll(c.money(cents), " ", "\u00a0") }
	r := strings.NewReplacer(
		"{solo}", price(TafsSoloCents), "{plus}", price(TafsSoloPlusCents),
		"{max}", price(TafsSoloMaxCents), "{seat}", price(CompanySeatCents))
	for i := range a.QA {
		a.QA[i][1] = r.Replace(a.QA[i][1])
	}
	return a
}

// tafsAskColours are each question's sticker colour and ink, and its tilt,
// in the order shown: text at 4.5:1 or more on each.
var tafsAskColours = [5][3]string{
	{"var(--straw)", "var(--ink)", "-1.2deg"},
	{"#3460f0", "#fff", "1deg"},
	{"var(--mint)", "var(--ink)", "-.8deg"},
	{"#8a3ff0", "#fff", "1.2deg"},
	{"var(--orange)", "var(--ink)", "-.6deg"},
}

// tafsAskStyle is question i's sticker colours and tilt.
func tafsAskStyle(i int) templ.Attributes {
	c := tafsAskColours[i]
	return templ.Attributes{"style": "--c:" + c[0] + ";--t:" + c[1] + ";--r:" + c[2]}
}

// TafsAskQA is the questions screen's questions and answers in lang.
func TafsAskQA(lang string) [][2]string {
	if _, ok := tafsAsks[lang]; !ok {
		return nil
	}
	a := tafsAskIn(lang)
	return a.QA[:]
}
