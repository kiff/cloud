package pages

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// The watch paragraph (the owner's "yes privacy", 19 Nov 2026 09:31 Paris)
// and Files part (a) are on both /tafs/privacy and /privacy, in every
// language, once each: the Apple Watch and Wear OS facts, amounts left out,
// a recording kept only until the phone transcribes it, and that delivered files are kept 30 days,
// reachable only by the account's members, and not shown in the apps yet.

type watchFilesLang struct {
	tafs, privacy           templ.Component
	shared, apple, wear     string
	filesItem, filesRetains string
	old                     string
	theFiles                string
}

var watchFilesLangs = map[string]watchFilesLang{
	"en": {
		tafs: TafsPrivacy(), privacy: Privacy(),
		shared:       "a watch holds no password or key, talks only to your paired phone, and never approves. It sends what you say to Coach, or to the taf you chose, only as text, through the phone, once you've allowed the AI. The watch's own speech service, Apple's or Google's, turns your words into that text. On Wear OS, if it stops before you've finished, your phone's own recognizer does it instead, on the phone. It can refuse, halt or send to Coach or a taf only while it has a screen lock or passcode and is unlocked. What you send to a taf goes into that taf's own chat, as if you'd written it on your phone. A taf's chat, amounts included, is read through the phone each time it's open, and the watch keeps only the recent messages its own section below describes.",
		apple:        "it shows your tafs and their pages without keeping them. It keeps your Inbox, in a file it can't read while it's locked: each held call as its taf's name and what it asks, without any amount the app recognizes by its currency sign, code or name, and Coach's replies to what you sent from the watch, as text. If you sign out on the watch, it also keeps that you did, until you sign in again on the watch. Apart from that, it keeps nothing unless the watch has a passcode. The Inbox goes when you sign out on the watch or your iPhone signs out, or the next time the app opens or closes without a passcode. It makes no recording, and the only notifications it shows are your iPhone's.",
		wear:         "it shows your account's email and today's calendar without keeping them. So that it opens at once, it keeps, encrypted, the count of what waits for you, and each taf's name and whether it's halted or paused: never an amount, a held call's details or a taf's chat. That's cleared when you sign out, when the watch locks or comes off your wrist, and after 24 hours. It keeps your Inbox, where each line is a taf's name and what it says, without any amount the app recognizes by its currency sign, code or name, and one message kept for later, as text. Signing out, on the watch or on the phone, clears all of it. For its tile, it also keeps the count of what waits for you, shown only while the watch is unlocked, and cleared when you sign out, or the next time the tile shows while the watch is locked or has no screen lock. After you sign out on the watch, it keeps a note that you did, until you sign in again. The Inbox also goes the next time the app opens or closes while the watch is locked or has no screen lock. A message kept for later stays until you send or delete it, since you asked for it to be sent. If the watch's speech service stops before you've finished, the watch sends the recording to your phone, which turns it into text on the phone itself, never on a server. The recording is deleted on both, once the text is back or you cancel, and after 2 minutes at most. Only the text goes on to Coach or your taf. A taf's result can stay in the watch's notifications until you dismiss it or sign out on the watch.",
		filesItem:    "Files your tafs deliver: 30 days from when the run made them, then deleted automatically within a day. Anyone on your account can delete one sooner with Delete now: the file itself is gone at once, with no copy kept; its name, size and the taf and run that made it can stay in the encrypted point-in-time copies of tafs's store for up to 35 days, used only to restore it after a failure. Removing a taf or deleting your account deletes its files. Sharing a file sends the file itself, and the copy you share stays with the app you shared it to. To download a file, we make a link for a signed-in member of your account that stops working after one minute; we make no other link to it.",
		filesRetains: "the files it delivers 30 days from the run that made them, then deleted automatically within a day, or sooner if someone on your account deletes one;",
		old:          "keeps nothing on disk",
		theFiles:     "and the files they deliver",
	},
	"de": {
		tafs: TafsPrivacyDE(), privacy: PrivacyDE(),
		shared:       "Eine Uhr hält kein Passwort und keinen Schlüssel, spricht nur mit deinem gekoppelten Telefon und genehmigt nie. Sie sendet, was du zu Coach oder zum gewählten taf sagst, nur als Text, über das Telefon, sobald du die KI erlaubt hast. Der eigene Sprachdienst der Uhr, der von Apple oder von Google, wandelt deine Worte in diesen Text um. Bei Wear OS übernimmt das, wenn er abbricht, bevor du fertig bist, die eigene Spracherkennung deines Handys, auf dem Handy. Sie kann nur ablehnen, anhalten oder an Coach oder einen taf senden, solange sie eine Displaysperre oder einen Code hat und entsperrt ist. Was du einem taf sendest, landet in dessen eigenem Chat, als hättest du es auf deinem Telefon geschrieben. Der Chat eines tafs, Beträge eingeschlossen, wird bei jedem Öffnen über das Telefon gelesen, und die Uhr bewahrt nur die neuesten Nachrichten auf, die ihr Abschnitt unten beschreibt.",
		apple:        "Sie zeigt deine tafs und ihre Seiten an, ohne sie aufzubewahren. Sie bewahrt deinen Eingang auf, in einer Datei, die sie nicht lesen kann, solange sie gesperrt ist: jeden zurückgehaltenen Aufruf als Namen seines tafs und das, worum er bittet, ohne einen Betrag, den die App an seinem Währungszeichen, -code oder -namen erkennt, und die Antworten von Coach auf das, was du von der Uhr gesendet hast, als Text. Wenn du dich auf der Uhr abmeldest, bewahrt sie außerdem auf, dass du das getan hast, bis du dich auf der Uhr wieder anmeldest. Abgesehen davon bewahrt sie nichts auf, solange die Uhr keinen Code hat. Der Eingang wird gelöscht, wenn du dich auf der Uhr abmeldest oder sich dein iPhone abmeldet, oder beim nächsten Öffnen oder Schließen der App ohne Code. Sie macht keine Aufnahme, und die einzigen Benachrichtigungen, die sie zeigt, sind die deines iPhone.",
		wear:         "Sie zeigt die E-Mail-Adresse deines Kontos und den heutigen Kalender an, ohne sie aufzubewahren. Damit sie sofort öffnet, bewahrt sie verschlüsselt die Zahl dessen auf, was auf dich wartet, sowie den Namen jedes tafs und ob er angehalten oder pausiert ist: nie einen Betrag, die Einzelheiten eines zurückgehaltenen Aufrufs oder den Chat eines tafs. Das wird gelöscht, wenn du dich abmeldest, wenn die Uhr sich sperrt oder du sie abnimmst, und nach 24 Stunden. Sie bewahrt deinen Eingang auf, in dem jede Zeile der Name eines tafs ist und das, was er sagt, ohne einen Betrag, den die App an seinem Währungszeichen, -code oder -namen erkennt, sowie eine für später aufbewahrte Nachricht, als Text. Abmelden, auf der Uhr oder auf dem Telefon, löscht all das. Für ihre Kachel bewahrt sie außerdem die Anzahl dessen auf, was auf dich wartet, angezeigt nur, solange die Uhr entsperrt ist, und gelöscht, wenn du dich abmeldest, oder beim nächsten Anzeigen der Kachel, während die Uhr gesperrt ist oder keine Displaysperre hat. Nachdem du dich auf der Uhr abgemeldet hast, bewahrt sie einen Vermerk darüber auf, bis du dich wieder anmeldest. Der Eingang wird außerdem beim nächsten Öffnen oder Schließen der App gelöscht, wenn die Uhr gesperrt ist oder keine Displaysperre hat. Eine für später aufbewahrte Nachricht bleibt, bis du sie sendest oder löschst, da du darum gebeten hast, dass sie gesendet wird. Bricht der Sprachdienst der Uhr ab, bevor du fertig bist, schickt die Uhr die Aufnahme an dein Handy, das sie auf dem Handy selbst in Text umwandelt, nie auf einem Server. Die Aufnahme wird auf beiden gelöscht, sobald der Text zurück ist oder du abbrichst, und spätestens nach 2 Minuten. Nur der Text geht an Coach oder deinen taf weiter. Das Ergebnis eines tafs kann in den Benachrichtigungen der Uhr bleiben, bis du es schließt oder dich auf der Uhr abmeldest.",
		filesItem:    "Dateien, die deine tafs liefern: 30 Tage ab dem Lauf, der sie erstellt hat, dann innerhalb eines Tages automatisch gelöscht. Alle in deinem Konto können eine Datei mit „Jetzt löschen“ früher löschen: Die Datei selbst ist sofort weg, ohne dass eine Kopie bleibt; ihr Name, ihre Größe sowie der taf und der Lauf, die sie erstellt haben, können bis zu 35 Tage in den verschlüsselten Point-in-Time-Kopien des Speichers von tafs bleiben, die nur dazu dienen, ihn nach einem Ausfall wiederherzustellen. Wenn ein taf entfernt oder dein Konto gelöscht wird, werden seine Dateien gelöscht. Beim Teilen einer Datei wird die Datei selbst gesendet, und die geteilte Kopie bleibt bei der App, mit der du sie geteilt hast. Zum Herunterladen erstellen wir für ein angemeldetes Mitglied deines Kontos einen Link, der nach einer Minute nicht mehr funktioniert; einen anderen Link dazu erstellen wir nicht.",
		filesRetains: "die Dateien, die er liefert, 30 Tage ab dem Lauf, der sie erstellt hat, dann innerhalb eines Tages automatisch gelöscht, oder früher, wenn jemand in deinem Konto eine löscht;",
		old:          "speichert nichts auf dem Datenträger",
		theFiles:     "und die Dateien, die er liefert",
	},
	"es": {
		tafs: TafsPrivacyES(), privacy: PrivacyES(),
		shared:       "un reloj no guarda ninguna contraseña ni clave, solo habla con tu teléfono emparejado y nunca aprueba. Envía lo que le dices a Coach, o al taf que elegiste, solo como texto, a través del teléfono, una vez que has permitido la IA. El propio servicio de voz del reloj, el de Apple o el de Google, convierte tus palabras en ese texto. En Wear OS, si se detiene antes de que termines, lo hace el reconocimiento de voz de tu teléfono, en el propio teléfono. Puede rechazar, detener o enviar a Coach o a un taf solo mientras tiene un bloqueo de pantalla o un código y está desbloqueado. Lo que envías a un taf va al chat propio de ese taf, como si lo hubieras escrito en tu teléfono. El chat de un taf, importes incluidos, se lee a través del teléfono cada vez que se abre, y el reloj solo guarda los mensajes recientes que describe su propio apartado, más abajo.",
		apple:        "muestra tus tafs y sus páginas sin guardarlos. Guarda tu Bandeja, en un archivo que no puede leer mientras está bloqueado: cada llamada retenida como el nombre de su taf y lo que pide, sin ningún importe que la app reconozca por su símbolo, código o nombre de moneda, y las respuestas de Coach a lo que enviaste desde el reloj, como texto. Si cierras sesión en el reloj, también guarda que lo hiciste, hasta que vuelvas a iniciar sesión en el reloj. Aparte de eso, no guarda nada si el reloj no tiene código. La Bandeja se borra cuando cierras sesión en el reloj o tu iPhone cierra sesión, o la próxima vez que la app se abre o se cierra sin código. No graba nada, y las únicas notificaciones que muestra son las de tu iPhone.",
		wear:         "muestra el correo de tu cuenta y el calendario de hoy sin guardarlos. Para abrirse al momento, guarda, cifrados, el número de lo que te espera, y el nombre de cada taf y si está bloqueado o en pausa: nunca un importe, los detalles de una llamada retenida ni el chat de un taf. Se borra cuando cierras sesión, cuando el reloj se bloquea o te lo quitas, y a las 24 horas. Guarda tu Bandeja, donde cada línea es el nombre de un taf y lo que dice, sin ningún importe que la app reconozca por su símbolo, código o nombre de moneda, y un mensaje guardado para más tarde, como texto. Cerrar sesión, en el reloj o en el teléfono, lo borra todo. Para su tarjeta, también guarda el número de lo que te espera, que solo se muestra mientras el reloj está desbloqueado y se borra cuando cierras sesión, o la próxima vez que la tarjeta se muestra mientras el reloj está bloqueado o no tiene bloqueo de pantalla. Después de que cierres sesión en el reloj, guarda una nota de que lo hiciste, hasta que vuelvas a iniciar sesión. La Bandeja también se borra la próxima vez que la app se abre o se cierra mientras el reloj está bloqueado o no tiene bloqueo de pantalla. Un mensaje guardado para más tarde se queda hasta que lo envías o lo eliminas, ya que pediste que se enviara. Si el servicio de voz del reloj se detiene antes de que termines, el reloj envía la grabación a tu teléfono, que la convierte en texto en el propio teléfono, nunca en un servidor. La grabación se borra en ambos en cuanto vuelve el texto o cancelas, y como mucho a los 2 minutos. Solo el texto llega a Coach o a tu taf. El resultado de un taf puede quedarse en las notificaciones del reloj hasta que lo descartes o cierres sesión en el reloj.",
		filesItem:    "Archivos que entregan tus tafs: 30 días desde la ejecución que los creó, y después se eliminan automáticamente en el plazo de un día. Cualquier miembro de tu cuenta puede eliminar uno antes con «Eliminar ahora»: el archivo desaparece al momento, sin que quede ninguna copia; su nombre, su tamaño y el taf y la ejecución que lo crearon pueden quedarse hasta 35 días en las copias cifradas para la recuperación a un momento dado del almacén de tafs, que solo se usan para restaurarlo tras un fallo. Eliminar un taf o eliminar tu cuenta elimina sus archivos. Compartir un archivo envía el propio archivo, y la copia que compartes se queda en la app con la que la compartiste. Para descargar un archivo, creamos para un miembro de tu cuenta con sesión iniciada un enlace que deja de funcionar al cabo de un minuto; no creamos ningún otro enlace a él.",
		filesRetains: "los archivos que entrega, 30 días desde la ejecución que los creó, y después se eliminan automáticamente en el plazo de un día, o antes si alguien de tu cuenta elimina uno;",
		old:          "no guarda nada en el disco",
		theFiles:     "y los archivos que entrega",
	},
	"fr": {
		tafs: TafsPrivacyFR(), privacy: PrivacyFR(),
		shared:       "une montre ne détient ni mot de passe ni clé, ne communique qu'avec votre téléphone associé, et n'approuve jamais. Elle n'envoie ce que vous dites à Coach, ou au taf que vous avez choisi, que sous forme de texte, via le téléphone, une fois que vous avez autorisé l'IA. C'est le service de reconnaissance vocale de la montre elle-même, celui d'Apple ou de Google, qui transforme vos paroles en ce texte. Sur Wear OS, s'il s'arrête avant que vous ayez fini, c'est la reconnaissance vocale de votre téléphone qui s'en charge, sur le téléphone. Elle ne peut refuser, bloquer ou envoyer à Coach ou à un taf que lorsqu'elle a un verrouillage d'écran ou un code et qu'elle est déverrouillée. Ce que vous envoyez à un taf va dans le chat de ce taf, comme si vous l'aviez écrit sur votre téléphone. La discussion d'un taf, montants compris, est lue via le téléphone à chaque ouverture, et la montre ne garde que les messages récents que décrit sa propre section ci-dessous.",
		apple:        "elle affiche vos tafs et leurs pages sans les garder. Elle garde votre Boîte de réception, dans un fichier qu'elle ne peut pas lire tant qu'elle est verrouillée : chaque appel retenu sous la forme du nom de son taf et de ce qu'il demande, sans aucun montant que l'app reconnaît à son symbole, son code ou son nom de devise, et les réponses de Coach à ce que vous avez envoyé depuis la montre, sous forme de texte. Si vous vous déconnectez sur la montre, elle garde aussi une trace de cette déconnexion, jusqu'à ce que vous vous reconnectiez sur la montre. À part cela, elle ne garde rien si la montre n'a pas de code. La Boîte de réception est effacée quand vous vous déconnectez sur la montre ou que votre iPhone se déconnecte, ou la prochaine fois que l'app s'ouvre ou se ferme sans code. Elle ne fait aucun enregistrement, et les seules notifications qu'elle affiche sont celles de votre iPhone.",
		wear:         "elle affiche l'adresse e-mail de votre compte et le calendrier du jour sans les garder. Pour s'ouvrir aussitôt, elle garde, chiffrés, le nombre de ce qui vous attend, ainsi que le nom de chaque taf et s'il est bloqué ou en pause : jamais un montant, le détail d'un appel retenu ou la discussion d'un taf. Tout cela est effacé quand vous vous déconnectez, quand la montre se verrouille ou quitte votre poignet, et au bout de 24 heures. Elle garde votre Boîte de réception, où chaque ligne est le nom d'un taf et ce qu'il dit, sans aucun montant que l'app reconnaît à son symbole, son code ou son nom de devise, et un message gardé pour plus tard, sous forme de texte. Vous déconnecter, sur la montre ou sur le téléphone, efface tout cela. Pour sa carte, elle garde aussi le nombre de ce qui vous attend, affiché seulement quand la montre est déverrouillée, et effacé quand vous vous déconnectez, ou la prochaine fois que la carte s'affiche alors que la montre est verrouillée ou n'a pas de verrouillage d'écran. Après une déconnexion sur la montre, elle garde une trace de cette déconnexion, jusqu'à ce que vous vous reconnectiez. La Boîte de réception est aussi effacée la prochaine fois que l'app s'ouvre ou se ferme alors que la montre est verrouillée ou n'a pas de verrouillage d'écran. Un message gardé pour plus tard reste jusqu'à ce que vous l'envoyiez ou le supprimiez, puisque vous avez demandé qu'il soit envoyé. Si le service de reconnaissance vocale de la montre s'arrête avant que vous ayez fini, la montre envoie l'enregistrement à votre téléphone, qui le transforme en texte sur le téléphone lui-même, jamais sur un serveur. L'enregistrement est effacé sur les deux dès que le texte revient ou que vous annulez, et au bout de 2 minutes au plus. Seul le texte est transmis à Coach ou à votre taf. Le résultat d'un taf peut rester dans les notifications de la montre jusqu'à ce que vous le fermiez ou que vous vous déconnectiez sur la montre.",
		filesItem:    "Fichiers livrés par vos tafs : 30 jours à partir de l'exécution qui les a créés, puis supprimés automatiquement dans un délai d'un jour. Tout membre de votre compte peut en supprimer un plus tôt avec « Supprimer maintenant » : le fichier lui-même disparaît aussitôt, sans qu'aucune copie ne soit gardée ; son nom, sa taille, ainsi que le taf et l'exécution qui l'ont créé peuvent rester jusqu'à 35 jours dans les copies chiffrées à un instant donné du stockage de tafs, qui ne servent qu'à le restaurer après une panne. Supprimer un taf ou supprimer votre compte supprime ses fichiers. Partager un fichier envoie le fichier lui-même, et la copie partagée reste dans l'app avec laquelle vous l'avez partagée. Pour télécharger un fichier, nous créons pour un membre connecté de votre compte un lien qui cesse de fonctionner au bout d'une minute ; nous ne créons aucun autre lien vers lui.",
		filesRetains: "les fichiers qu'il livre 30 jours à partir de l'exécution qui les a créés, puis supprimés automatiquement dans un délai d'un jour, ou plus tôt si quelqu'un de votre compte en supprime un ;",
		old:          "ne garde rien sur disque",
		theFiles:     "et les fichiers qu'il livre",
	},
	"it": {
		tafs: TafsPrivacyIT(), privacy: PrivacyIT(),
		shared:       "un orologio non contiene password né chiavi, comunica solo con il tuo telefono associato e non approva mai. Invia ciò che dici a Coach, o al taf che hai scelto, solo come testo, tramite il telefono, dopo che hai consentito l'IA. Il servizio vocale dell'orologio stesso, di Apple o di Google, trasforma le tue parole in quel testo. Su Wear OS, se si ferma prima che tu abbia finito, lo fa il riconoscimento vocale del tuo telefono, sul telefono stesso. Può rifiutare, bloccare o inviare a Coach o a un taf solo mentre ha un blocco schermo o un codice ed è sbloccato. Ciò che invii a un taf va nella chat di quel taf, come se l'avessi scritto sul telefono. La chat di un taf, importi compresi, viene letta tramite il telefono ogni volta che è aperta, e l'orologio conserva solo i messaggi recenti descritti nella sua sezione qui sotto.",
		apple:        "mostra i tuoi taf e le loro pagine senza conservarli. Conserva la tua sezione In arrivo, in un file che non può leggere mentre è bloccato: ogni chiamata trattenuta come il nome del suo taf e ciò che chiede, senza alcun importo che l'app riconosca dal simbolo, dal codice o dal nome della valuta, e le risposte di Coach a ciò che hai inviato dall'orologio, come testo. Se ti disconnetti sull'orologio, conserva anche una nota di questa disconnessione, finché non accedi di nuovo sull'orologio. A parte questo, non conserva nulla se l'orologio non ha un codice. La sezione In arrivo viene cancellata quando ti disconnetti sull'orologio o il tuo iPhone si disconnette, o la volta successiva che l'app si apre o si chiude senza codice. Non fa registrazioni, e le uniche notifiche che mostra sono quelle del tuo iPhone.",
		wear:         "mostra l'email del tuo account e il calendario di oggi senza conservarli. Per aprirsi subito, conserva, cifrati, il numero di ciò che ti aspetta, e il nome di ogni taf e se è bloccato o in pausa: mai un importo, i dettagli di una chiamata trattenuta o la chat di un taf. Tutto questo viene cancellato quando esci, quando l'orologio si blocca o lo togli dal polso, e dopo 24 ore. Conserva la tua sezione In arrivo, dove ogni riga è il nome di un taf e ciò che dice, senza alcun importo che l'app riconosca dal simbolo, dal codice o dal nome della valuta, e un messaggio conservato per dopo, come testo. Disconnetterti, sull'orologio o sul telefono, cancella tutto. Per il suo riquadro, conserva anche il numero di ciò che ti aspetta, mostrato solo mentre l'orologio è sbloccato, e cancellato quando ti disconnetti, o la volta successiva che il riquadro viene mostrato mentre l'orologio è bloccato o non ha un blocco schermo. Dopo una disconnessione sull'orologio, ne conserva una nota, finché non accedi di nuovo. La sezione In arrivo viene cancellata anche la volta successiva che l'app si apre o si chiude mentre l'orologio è bloccato o non ha un blocco schermo. Un messaggio conservato per dopo resta finché non lo invii o lo elimini, perché hai chiesto che venga inviato. Se il servizio vocale dell'orologio si ferma prima che tu abbia finito, l'orologio invia la registrazione al telefono, che la trasforma in testo sul telefono stesso, mai su un server. La registrazione viene cancellata su entrambi appena torna il testo o annulli, e al massimo dopo 2 minuti. Solo il testo arriva a Coach o al tuo taf. Il risultato di un taf può restare nelle notifiche dell'orologio finché non lo chiudi o ti disconnetti sull'orologio.",
		filesItem:    "File consegnati dai tuoi taf: 30 giorni dall'esecuzione che li ha creati, poi cancellati automaticamente entro un giorno. Chiunque nel tuo account può eliminarne uno prima con «Elimina ora»: il file stesso sparisce subito, senza che ne resti alcuna copia; il suo nome, la sua dimensione e il taf e l'esecuzione che lo hanno creato possono restare fino a 35 giorni nelle copie point-in-time cifrate dell'archivio di tafs, usate solo per ripristinarlo dopo un guasto. Rimuovere un taf o eliminare il tuo account elimina i suoi file. Condividere un file invia il file stesso, e la copia condivisa resta nell'app con cui l'hai condivisa. Per scaricare un file, creiamo per un membro del tuo account che ha effettuato l'accesso un link che smette di funzionare dopo un minuto; non creiamo nessun altro link al file.",
		filesRetains: "i file che consegna per 30 giorni dall'esecuzione che li ha creati, poi cancellati automaticamente entro un giorno, o prima se qualcuno nel tuo account ne elimina uno;",
		old:          "non conserva nulla sul disco",
		theFiles:     "e i file che consegna",
	},
	"nl": {
		tafs: TafsPrivacyNL(), privacy: PrivacyNL(),
		shared:       "een horloge bevat geen wachtwoord of sleutel, praat alleen met je gekoppelde telefoon en keurt nooit goed. Het stuurt wat je tegen Coach of tegen het gekozen taf zegt alleen als tekst, via de telefoon, zodra je de AI hebt toegestaan. De eigen spraakdienst van het horloge, die van Apple of van Google, zet je woorden om in die tekst. Op Wear OS doet de spraakherkenning van je telefoon dat, op de telefoon zelf, als die dienst stopt voordat je klaar bent. Het kan alleen weigeren, stilzetten of naar Coach of een taf sturen zolang het een schermvergrendeling of toegangscode heeft en ontgrendeld is. Wat je naar een taf stuurt, komt in de eigen chat van dat taf, alsof je het op je telefoon had geschreven. De chat van een taf, bedragen inbegrepen, wordt elke keer dat hij open is via de telefoon gelezen, en het horloge bewaart alleen de recente berichten die zijn eigen deel hieronder beschrijft.",
		apple:        "het toont je tafs en hun pagina's zonder ze te bewaren. Het bewaart je Inbox, in een bestand dat het niet kan lezen zolang het vergrendeld is: elke vastgehouden aanroep als de naam van zijn taf en wat het vraagt, zonder bedrag dat de app herkent aan het valutateken, de valutacode of de valutanaam, en de antwoorden van Coach op wat je vanaf het horloge stuurde, als tekst. Als je op het horloge uitlogt, bewaart het ook dat je dat deed, tot je op het horloge weer inlogt. Verder bewaart het niets als het horloge geen toegangscode heeft. De Inbox verdwijnt als je op het horloge uitlogt of je iPhone uitlogt, of de volgende keer dat de app opent of sluit zonder toegangscode. Het neemt niets op, en de enige meldingen die het toont zijn die van je iPhone.",
		wear:         "het toont het e-mailadres van je account en de agenda van vandaag zonder ze te bewaren. Om meteen te openen, bewaart het, versleuteld, het aantal van wat op je wacht, en de naam van elk taf en of het stilgezet of gepauzeerd is: nooit een bedrag, de details van een vastgehouden aanroep of de chat van een taf. Dat wordt gewist als je uitlogt, als het horloge vergrendelt of van je pols gaat, en na 24 uur. Het bewaart je Inbox, waarin elke regel de naam van een taf is en wat het zegt, zonder bedrag dat de app herkent aan het valutateken, de valutacode of de valutanaam, en één bericht dat voor later is bewaard, als tekst. Uitloggen, op het horloge of op de telefoon, wist dat allemaal. Voor de tegel bewaart het ook hoeveel er op je wacht, alleen getoond zolang het horloge ontgrendeld is, en gewist als je uitlogt, of de volgende keer dat de tegel wordt getoond terwijl het horloge vergrendeld is of geen schermvergrendeling heeft. Nadat je op het horloge hebt uitgelogd, bewaart het een notitie daarvan, tot je weer inlogt. De Inbox verdwijnt ook de volgende keer dat de app opent of sluit terwijl het horloge vergrendeld is of geen schermvergrendeling heeft. Een bericht dat voor later is bewaard, blijft tot je het verstuurt of verwijdert, omdat je hebt gevraagd het te versturen. Stopt de spraakdienst van het horloge voordat je klaar bent, dan stuurt het horloge de opname naar je telefoon, die er op de telefoon zelf tekst van maakt, nooit op een server. De opname wordt op beide gewist zodra de tekst terug is of je annuleert, en uiterlijk na 2 minuten. Alleen de tekst gaat naar Coach of je taf. Het resultaat van een taf kan in de meldingen van het horloge blijven tot je het wegveegt of op het horloge uitlogt.",
		filesItem:    "Bestanden die je tafs afleveren: 30 dagen vanaf de run die ze maakte, daarna binnen een dag automatisch verwijderd. Iedereen in je account kan er eerder een verwijderen met ‘Nu verwijderen’: het bestand zelf is meteen weg, zonder dat er een kopie blijft; de naam, de grootte en het taf en de run die het maakten, kunnen tot 35 dagen blijven in de versleutelde point-in-time-kopieën van de opslag van tafs, die alleen worden gebruikt om die na een storing te herstellen. Een taf verwijderen of je account verwijderen, verwijdert de bestanden ervan. Een bestand delen verstuurt het bestand zelf, en de gedeelde kopie blijft bij de app waarmee je het deelde. Om een bestand te downloaden, maken we voor een ingelogd lid van je account een link die na één minuut niet meer werkt; een andere link ernaar maken we niet.",
		filesRetains: "de bestanden die het aflevert 30 dagen vanaf de run die ze maakte, daarna binnen een dag automatisch verwijderd, of eerder als iemand in je account er een verwijdert;",
		old:          "bewaart niets op schijf",
		theFiles:     "en de bestanden die het aflevert",
	},
	"pl": {
		tafs: TafsPrivacyPL(), privacy: PrivacyPL(),
		shared:       "zegarek nie przechowuje hasła ani klucza, komunikuje się tylko z Twoim sparowanym telefonem i nigdy nie zatwierdza. To, co mówisz do Coacha lub do wybranego tafa, wysyła tylko jako tekst, przez telefon, gdy już zezwolisz na AI. Własna usługa rozpoznawania mowy zegarka, Apple lub Google, zamienia Twoje słowa na ten tekst. Na Wear OS, jeśli przerwie, zanim skończysz, robi to rozpoznawanie mowy Twojego telefonu, na samym telefonie. Może odrzucić, zablokować lub wysłać do Coacha lub do tafa tylko wtedy, gdy ma blokadę ekranu lub kod i jest odblokowany. To, co wysyłasz do tafa, trafia do jego własnego czatu, tak samo jak wiadomość napisana na telefonie. Czat tafa, łącznie z kwotami, jest odczytywany przez telefon przy każdym otwarciu, a zegarek przechowuje tylko ostatnie wiadomości opisane w jego sekcji poniżej.",
		apple:        "pokazuje Twoje tafy i ich strony, nie przechowując ich. Przechowuje Twoją Skrzynkę, w pliku, którego nie może odczytać, gdy jest zablokowany: każde oczekujące wywołanie jako nazwę jego tafa i to, o co prosi, bez kwoty, którą aplikacja rozpoznaje po symbolu, kodzie lub nazwie waluty, oraz odpowiedzi Coacha na to, co wysłano z zegarka, jako tekst. Jeśli wylogujesz się na zegarku, przechowuje też informację o tym wylogowaniu, dopóki nie zalogujesz się ponownie na zegarku. Poza tym nie przechowuje niczego, jeśli zegarek nie ma kodu. Skrzynka znika, gdy wylogujesz się na zegarku lub Twój iPhone się wyloguje, albo przy następnym otwarciu lub zamknięciu aplikacji bez kodu. Niczego nie nagrywa, a jedyne powiadomienia, jakie pokazuje, to powiadomienia Twojego iPhone’a.",
		wear:         "pokazuje adres e-mail Twojego konta i dzisiejszy kalendarz, nie przechowując ich. Aby otwierać się od razu, przechowuje, zaszyfrowane, liczbę tego, co na Ciebie czeka, oraz nazwę każdego tafa i to, czy jest zablokowany, czy wstrzymany: nigdy kwoty, szczegółów oczekującego wywołania ani czatu tafa. Jest to usuwane, gdy się wylogujesz, gdy zegarek się zablokuje lub zdejmiesz go z nadgarstka, i po 24 godzinach. Przechowuje Twoją Skrzynkę, w której każdy wiersz to nazwa tafa i to, co mówi, bez kwoty, którą aplikacja rozpoznaje po symbolu, kodzie lub nazwie waluty, oraz jedną wiadomość zachowaną na później, jako tekst. Wylogowanie, na zegarku lub na telefonie, czyści to wszystko. Na potrzeby kafelka przechowuje też liczbę tego, co czeka na Ciebie, pokazywaną tylko wtedy, gdy zegarek jest odblokowany, i czyszczoną przy wylogowaniu albo przy następnym wyświetleniu kafelka, gdy zegarek jest zablokowany lub nie ma blokady ekranu. Po wylogowaniu na zegarku przechowuje informację o tym wylogowaniu, dopóki nie zalogujesz się ponownie. Skrzynka znika też przy następnym otwarciu lub zamknięciu aplikacji, gdy zegarek jest zablokowany albo nie ma blokady ekranu. Wiadomość zachowana na później zostaje, dopóki jej nie wyślesz lub nie usuniesz, bo jej wysłanie zostało zlecone. Jeśli usługa rozpoznawania mowy zegarka przerwie, zanim skończysz, zegarek wysyła nagranie do Twojego telefonu, który zamienia je na tekst na samym telefonie, nigdy na serwerze. Nagranie jest usuwane na obu urządzeniach, gdy tylko wróci tekst lub anulujesz, i najpóźniej po 2 minutach. Do Coacha lub Twojego tafa trafia tylko tekst. Wynik tafa może zostać w powiadomieniach zegarka, dopóki go nie zamkniesz lub nie wylogujesz się na zegarku.",
		filesItem:    "Pliki dostarczane przez Twoje tafy: 30 dni od uruchomienia, które je utworzyło, a potem automatycznie usuwane w ciągu doby. Każdy członek Twojego konta może usunąć plik wcześniej przyciskiem „Usuń teraz”: sam plik znika od razu i nie zostaje żadna kopia; jego nazwa, rozmiar oraz taf i uruchomienie, które go utworzyły, mogą pozostać do 35 dni w szyfrowanych kopiach do odtwarzania do punktu w czasie magazynu tafs, używanych wyłącznie do odtworzenia go po awarii. Usunięcie tafa lub usunięcie Twojego konta usuwa jego pliki. Udostępnienie pliku wysyła sam plik, a udostępniona kopia zostaje w aplikacji, w której ją udostępniono. Aby pobrać plik, tworzymy dla zalogowanego członka Twojego konta link, który przestaje działać po minucie; nie tworzymy do niego żadnego innego linku.",
		filesRetains: "pliki, które dostarcza, 30 dni od uruchomienia, które je utworzyło, a potem automatycznie usuwane w ciągu doby albo wcześniej, jeśli ktoś z Twojego konta usunie plik;",
		old:          "nie przechowuje niczego na dysku",
		theFiles:     "każdego tafa oraz pli",
	},
	"pt": {
		tafs: TafsPrivacyPT(), privacy: PrivacyPT(),
		shared:       "um relógio não tem palavra-passe nem chave, comunica apenas com o telemóvel emparelhado e nunca aprova. Envia o que diz ao Coach, ou ao taf que escolheu, apenas como texto, através do telemóvel, depois de ter autorizado a IA. O próprio serviço de voz do relógio, da Apple ou da Google, converte as suas palavras nesse texto. No Wear OS, se parar antes de terminar, é o reconhecimento de voz do telemóvel que o faz, no próprio telemóvel. Só pode recusar, bloquear ou enviar ao Coach ou a um taf enquanto tiver um bloqueio de ecrã ou um código de acesso e estiver desbloqueado. O que envia a um taf vai para o chat desse taf, como se o tivesse escrito no telemóvel. A conversa de um taf, montantes incluídos, é lida através do telemóvel sempre que está aberta, e o relógio guarda apenas as mensagens recentes que a sua secção abaixo descreve.",
		apple:        "mostra os seus tafs e as respetivas páginas sem os guardar. Guarda a sua Caixa de entrada, num ficheiro que não consegue ler enquanto está bloqueado: cada chamada retida como o nome do seu taf e o que pede, sem nenhum montante que a app reconheça pelo símbolo, código ou nome da moeda, e as respostas do Coach ao que enviou a partir do relógio, como texto. Se terminar a sessão no relógio, guarda também que o fez, até voltar a iniciar sessão no relógio. Fora isso, não guarda nada se o relógio não tiver código de acesso. A Caixa de entrada é apagada quando termina a sessão no relógio ou o iPhone termina a sessão, ou da próxima vez que a app abre ou fecha sem código de acesso. Não faz gravações, e as únicas notificações que mostra são as do iPhone.",
		wear:         "mostra o email da sua conta e o calendário de hoje sem os guardar. Para abrir de imediato, guarda, cifrados, o número do que espera por si, e o nome de cada taf e se está bloqueado ou em pausa: nunca um montante, os detalhes de uma chamada retida ou a conversa de um taf. Isso é apagado quando termina a sessão, quando o relógio bloqueia ou o tira do pulso, e ao fim de 24 horas. Guarda a sua Caixa de entrada, onde cada linha é o nome de um taf e o que diz, sem nenhum montante que a app reconheça pelo símbolo, código ou nome da moeda, e uma mensagem guardada para mais tarde, como texto. Terminar a sessão, no relógio ou no telemóvel, apaga tudo isso. Para o seu mosaico, guarda também o número do que espera por si, mostrado apenas enquanto o relógio está desbloqueado, e apagado quando termina a sessão, ou da próxima vez que o mosaico é mostrado enquanto o relógio está bloqueado ou não tem bloqueio de ecrã. Depois de terminar a sessão no relógio, guarda uma nota disso, até voltar a iniciar sessão. A Caixa de entrada também é apagada da próxima vez que a app abre ou fecha enquanto o relógio está bloqueado ou não tem bloqueio de ecrã. Uma mensagem guardada para mais tarde fica até a enviar ou eliminar, já que pediu que fosse enviada. Se o serviço de voz do relógio parar antes de terminar, o relógio envia a gravação para o telemóvel, que a converte em texto no próprio telemóvel, nunca num servidor. A gravação é apagada em ambos assim que o texto regressa ou cancela, e no máximo ao fim de 2 minutos. Só o texto segue para o Coach ou para o seu taf. O resultado de um taf pode ficar nas notificações do relógio até o dispensar ou terminar a sessão no relógio.",
		filesItem:    "Ficheiros entregues pelos seus tafs: 30 dias a partir da execução que os criou, depois apagados automaticamente no prazo de um dia. Qualquer membro da sua conta pode eliminar um mais cedo com «Eliminar agora»: o próprio ficheiro desaparece de imediato, sem ficar nenhuma cópia; o seu nome, o seu tamanho e o taf e a execução que o criaram podem ficar até 35 dias nas cópias encriptadas de recuperação para um ponto no tempo do armazenamento do tafs, usadas apenas para o restaurar após uma falha. Remover um taf ou eliminar a sua conta elimina os seus ficheiros. Partilhar um ficheiro envia o próprio ficheiro, e a cópia partilhada fica na app com que a partilhou. Para descarregar um ficheiro, criamos para um membro da sua conta com sessão iniciada uma ligação que deixa de funcionar ao fim de um minuto; não criamos nenhuma outra ligação para ele.",
		filesRetains: "os ficheiros que entrega durante 30 dias a partir da execução que os criou, depois apagados automaticamente no prazo de um dia, ou mais cedo se alguém da sua conta eliminar um;",
		old:          "não guarda nada no disco",
		theFiles:     "e os ficheiros que entrega",
	},
}

var watchFilesSpace = regexp.MustCompile(`\s+`)

// renderText renders a page and returns its text with tags removed and
// whitespace collapsed, so wrapped source lines compare as one sentence.
func renderText(t *testing.T, c templ.Component) string {
	t.Helper()
	var b bytes.Buffer
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := strings.NewReplacer("&#39;", "'", "&#34;", `"`, "&amp;", "&").Replace(b.String())
	s = regexp.MustCompile(`<[^>]*>`).ReplaceAllString(s, " ")
	return watchFilesSpace.ReplaceAllString(s, " ")
}

func TestPrivacyPagesCarryWatchAndFilesText(t *testing.T) {
	for lang, l := range watchFilesLangs {
		for name, page := range map[string]templ.Component{"/tafs/privacy": l.tafs, "/privacy": l.privacy} {
			s := renderText(t, page)
			for what, want := range map[string]string{"shared": l.shared, "Apple Watch": l.apple, "Wear OS": l.wear} {
				if n := strings.Count(s, want); n != 1 {
					t.Errorf("%s %s: the %s watch text appears %d times, want 1", lang, name, what, n)
				}
			}
			// What tafs keeps names the files it delivers: §3 and §4 on
			// /tafs/privacy, the processor list on /privacy.
			wantFiles := map[string]int{"/tafs/privacy": 2, "/privacy": 1}[name]
			if n := strings.Count(s, l.theFiles); n != wantFiles {
				t.Errorf("%s %s: %q appears %d times, want %d", lang, name, l.theFiles, n, wantFiles)
			}
			if strings.Contains(s, l.old) {
				t.Errorf("%s %s: the old watch text is still there", lang, name)
			}
			if name == "/tafs/privacy" && strings.Count(s, l.filesItem) != 1 {
				t.Errorf("%s %s: the delivered-files item is missing", lang, name)
			}
			if name == "/privacy" && strings.Count(s, l.filesRetains) != 1 {
				t.Errorf("%s %s: delivered files' retention is missing", lang, name)
			}
		}
	}
}

// Files (b), the owner's yes of 19 Nov 2026 16:27 Paris: /tafs/privacy §4 says
// everyone on the account can see the files tafs deliver, in every language.
var filesSeenByAll = map[string]string{
	"en": "Everyone on your account can see the files your tafs deliver.",
	"de": "Alle in deinem Konto können die Dateien sehen, die deine tafs liefern.",
	"es": "Todos los miembros de tu cuenta pueden ver los archivos que entregan tus tafs.",
	"fr": "Tous les membres de votre compte peuvent voir les fichiers livrés par vos tafs.",
	"it": "Tutti i membri del tuo account possono vedere i file consegnati dai tuoi taf.",
	"nl": "Iedereen in je account kan de bestanden zien die je tafs afleveren.",
	"pl": "Wszyscy członkowie Twojego konta widzą pliki dostarczane przez Twoje tafy.",
	"pt": "Todos os membros da sua conta podem ver os ficheiros entregues pelos seus tafs.",
}

func TestTafsPrivacySaysEveryoneOnTheAccountSeesDeliveredFiles(t *testing.T) {
	for lang, line := range filesSeenByAll {
		if n := strings.Count(renderText(t, watchFilesLangs[lang].tafs), line); n != 1 {
			t.Errorf("%s /tafs/privacy: %q appears %d times, want 1", lang, line, n)
		}
	}
}

// The watch's filtered text (a notification's words, the Inbox and the kept
// threads) is said to leave out only the amounts the app recognizes by a
// currency sign, code or name, which is what the filter does; "never an
// amount" stays only where nothing but a count and names is kept, and for
// the push itself. A watch mirroring the phone's alert can show what it shows.
func TestPrivacyPagesSayWhatTheWatchFilterLeavesOut(t *testing.T) {
	const narrowed = "without any amount the app recognizes by its currency sign, code or name"
	for name, page := range map[string]templ.Component{"/tafs/privacy": TafsPrivacy(), "/privacy": Privacy()} {
		s := renderText(t, page)
		if n := strings.Count(s, narrowed); n != 5 {
			t.Errorf("%s: the narrowed amount line appears %d times, want 5", name, n)
		}
		if n := strings.Count(s, "never an amount"); n != 2 {
			t.Errorf("%s: \"never an amount\" appears %d times, want 2 (the Wear OS count and the push)", name, n)
		}
		if n := strings.Count(s, "A watch that mirrors such an alert can show the same."); n != 1 {
			t.Errorf("%s: the mirrored alert's line appears %d times, want 1", name, n)
		}
	}
}

// The Chrome item says what a taf's page text has masked, with its limit, in
// every language: card numbers cut to the last four, and keys, tokens, IBANs
// and links carrying a credential where they can be recognized (Chrome 0.2.33
// and planque, by the shared text-secret-mask vector).
func TestPrivacyPagesSayWhatChromeMasks(t *testing.T) {
	s := renderText(t, TafsPrivacy())
	const want = "In that text, card numbers are cut to their last four digits, and keys, tokens, IBANs and links that carry a password or token are masked where they can be recognized."
	if n := strings.Count(s, want); n != 1 {
		t.Errorf("/tafs/privacy: the Chrome masking line appears %d times, want 1", n)
	}
	files, err := filepath.Glob("*_tafs_privacy.templ")
	if err != nil || len(files) != 48 {
		t.Fatalf("want 48 translated privacy templates, got %d (%v)", len(files), err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), "IBAN"); n != 1 {
			t.Errorf("%s: names IBAN %d times, want 1 (the Chrome item)", f, n)
		}
	}
}
