package words

// A call that asks every call for what its answer hands out, or for a value
// it carries out, held with the line that says which: a read whose answer
// holds a link or a key that opens without signing in (a charge read's
// receipt link), or a browser call that sends a value from the owner's records
// to a site. As a held reason each starts with a capital, as EachCallAsks
// does, and names no tool. Kept apart from Cards, whose lines a language must
// have whole: a language adds its line here, and one without it says
// EachCallAsks, never English and never that the call moves money.
var handsOutRead = map[*Words]string{
	&en: "This only reads, but its answer holds a link or a key that opens without signing in, so check what it reads before you approve it",
	&de: "Damit wird nur gelesen, aber die Antwort enthält einen Link oder Schlüssel, der sich ohne Anmeldung öffnen lässt; prüfe also, was gelesen wird, bevor du es genehmigst",
	&es: "Esto solo lee, pero su respuesta contiene un enlace o una clave que se abre sin iniciar sesión, así que comprueba qué lee antes de aprobarlo",
	&fr: "Ceci ne fait que lire, mais sa réponse contient un lien ou une clé qui s'ouvre sans connexion, alors vérifiez ce qu'il lit avant de l'approuver",
	&it: "Questo legge soltanto, ma la sua risposta contiene un link o una chiave che si apre senza accedere, quindi controlla cosa legge prima di approvarlo",
	&nl: "Dit leest alleen, maar het antwoord bevat een link of sleutel die zonder inloggen opent, dus controleer wat het leest voordat je het goedkeurt",
	&pl: "To tylko odczytuje, ale odpowiedź zawiera link lub klucz, który otwiera się bez logowania, więc sprawdź, co odczytuje, zanim to zatwierdzisz",
	&pt: "Isto apenas lê, mas a resposta contém um link ou uma chave que abre sem iniciar sessão, por isso verifique o que lê antes de o aprovar",
}

// handOver is the line for a read connected to hand its links over: the yes to
// it is what lets them through, so it says who gets them.
var handOver = map[*Words]string{
	&en: "This gives your agent the links and codes in what it reads, and whoever has one can use it, so check what it reads before you approve it",
	&de: "Damit bekommt dein Agent die Links und Codes aus dem, was er liest, und wer einen hat, kann ihn benutzen; prüfe also, was gelesen wird, bevor du es genehmigst",
	&es: "Esto le da a tu agente los enlaces y códigos de lo que lee, y quien tenga uno puede usarlo, así que comprueba qué lee antes de aprobarlo",
	&fr: "Ceci donne à votre agent les liens et les codes de ce qu'il lit, et quiconque en a un peut s'en servir, alors vérifiez ce qu'il lit avant de l'approuver",
	&it: "Questo dà al tuo agente i link e i codici di ciò che legge, e chi ne ha uno può usarlo, quindi controlla cosa legge prima di approvarlo",
	&nl: "Dit geeft je agent de links en codes in wat hij leest, en wie er een heeft kan die gebruiken, dus controleer wat het leest voordat je het goedkeurt",
	&pl: "To przekazuje Twojemu agentowi linki i kody z tego, co odczytuje, a każdy, kto je ma, może ich użyć, więc sprawdź, co odczytuje, zanim to zatwierdzisz",
	&pt: "Isto dá ao seu agente os links e os códigos do que lê, e quem tiver um pode usá-lo, por isso verifique o que lê antes de o aprovar",
}

var recordsOut = map[*Words]string{
	&en: "This sends a value from your records to a site, so check what it sends before you approve it",
	&de: "Damit wird ein Wert aus deinen Unterlagen an eine Website gesendet; prüfe also, was gesendet wird, bevor du es genehmigst",
	&es: "Esto envía un dato de tus registros a un sitio, así que comprueba qué envía antes de aprobarlo",
	&fr: "Ceci envoie une valeur de vos dossiers à un site, alors vérifiez ce qu'il envoie avant de l'approuver",
	&it: "Questo invia un dato dei tuoi archivi a un sito, quindi controlla cosa invia prima di approvarlo",
	&nl: "Dit stuurt een gegeven uit je administratie naar een site, dus controleer wat het verstuurt voordat je het goedkeurt",
	&pl: "To wysyła wartość z Twoich danych do witryny, więc sprawdź, co wysyła, zanim to zatwierdzisz",
	&pt: "Isto envia um dado dos seus registos para um site, por isso verifique o que envia antes de o aprovar",
}

// HeldHandsOutRead is w's line for a held read whose answer hands out access,
// or "" when w has none yet.
func (w *Words) HeldHandsOutRead() string {
	return heldLine(handsOutRead, handsOutReadVariant, w)
}

// HeldHandOver is w's line for a held read that hands its links over, or ""
// when w has none yet.
func (w *Words) HeldHandOver() string {
	return heldLine(handOver, handOverVariant, w)
}

// HeldRecordsOut is w's line for a held call carrying a value from the
// owner's records to a site, or "" when w has none yet.
func (w *Words) HeldRecordsOut() string {
	return heldLine(recordsOut, recordsOutVariant, w)
}

// The three lines in a regional variant's own words.
var (
	handsOutReadVariant = map[Lang]string{
		"pt-BR": "Isso só lê, mas a resposta tem um link ou uma chave que abre sem entrar, então confira o que lê antes de aprovar",
	}
	handOverVariant = map[Lang]string{
		"pt-BR": "Isso dá ao seu agente os links e os códigos do que ele lê, e quem tiver um pode usar, então confira o que ele lê antes de aprovar",
	}
	recordsOutVariant = map[Lang]string{
		"pt-BR": "Isso envia um dado dos seus registros para um site, então confira o que envia antes de aprovar",
	}
)
