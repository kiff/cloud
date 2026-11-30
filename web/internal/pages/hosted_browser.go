package pages

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// HostedBrowserForCustomers is true once planque's hosted browser (the
// browser KIFF runs for a taf when the owner's own Chrome isn't used) is
// offered beyond test accounts. /tafs/privacy describes it only then. It's
// page first: hosted_browser.json turns true, and its deploy is live, before
// PLANQUE_BROWSER_TENANTS names any account that isn't a test account.
var HostedBrowserForCustomers = mustHostedBrowser(hostedBrowserJSON)

// hostedBrowserSwitches are the hosted browser's features that change what
// /tafs/privacy says, each page first like customers: its switch turns true,
// and that deploy is live, before planque's own switch names a customer's
// account. Pictures is planque's evidence pictures (PLANQUE_EVIDENCE),
// downloads its kept downloads (PLANQUE_BROWSER_DOWNLOADS), and health its
// sign-in check (a site on planque's reviewed health pages). While all three
// are false, the paragraph is today's, "no screenshot … is kept" included.
// Pay is planque's payment service at a checkout (card fill for a purchase
// the owner approved): while it's false, the paragraph says the taf "can't
// pay or place an order". Its words are empty in every language, so it
// can't be true until they're written, together with KIFF's terms §3A and
// tafs's terms, which say the same of payments.
var hostedBrowserSwitches = mustHostedBrowserSwitches(hostedBrowserJSON)

//go:embed hosted_browser.json
var hostedBrowserJSON []byte

type browserSwitches struct{ Customers, Pictures, Downloads, Health, Pay bool }

func mustHostedBrowser(b []byte) bool { return mustHostedBrowserSwitches(b).Customers }

func mustHostedBrowserSwitches(b []byte) browserSwitches {
	var v struct {
		Customers *bool `json:"customers"`
		Pictures  *bool `json:"pictures"`
		Downloads *bool `json:"downloads"`
		Health    *bool `json:"health"`
		Pay       *bool `json:"pay"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Customers == nil || v.Pictures == nil || v.Downloads == nil || v.Health == nil || v.Pay == nil {
		panic("pages: hosted_browser.json: want {\"customers\", \"pictures\", \"downloads\", \"health\", \"pay\"}, each true|false")
	}
	return browserSwitches{*v.Customers, *v.Pictures, *v.Downloads, *v.Health, *v.Pay}
}

// hostedBrowserWords is the hosted browser's item in /tafs/privacy's list of
// where a taf works, per language: its label and its text. Every line rests
// on planque's code: one session per call, closed at its end, in a fresh
// profile; the owner's sign-in typed in a live view, never stored or logged;
// the cookies sealed to the connection and deleted on disconnect; the values
// of password, card and code fields removed (browser.Mask), card numbers cut
// to their last four digits; no typing into those fields (secret_field), no
// pay or order (payment_step, and browse_pay off); the page before and after
// a change in the call's result, masked, at most 4 KB; no screenshot kept
// (Server.Evidence unset). A screenshot wired later changes this text in the
// same change.
type hostedBrowserItem struct{ Label, Text string }

func hostedBrowserWords(lang string) hostedBrowserItem {
	w, ok := hostedBrowserText[lang]
	if !ok {
		lang, w = "en", hostedBrowserText["en"]
	}
	w.Text = withBrowserSwitches(w.Text, lang, hostedBrowserSwitches)
	return w
}

// hostedBrowserOn is, per language, what a switched-on feature says in place
// of the no-screenshot sentence: the evidence pictures, the kept downloads,
// what both have in common (who opens them, when they go), and the sign-in
// check. A switch can't be true without them in every language
// (TestEveryBrowserSwitchOnHasItsWords). Kept says that only the people who
// manage the account's tafs can open the pictures and files: true once
// planque's evidence and file reads refuse API and agent-bound keys, so
// pictures and downloads turn true only after that refusal is live.
type hostedBrowserOnItem struct{ Pictures, Downloads, Kept, Health, Pay string }

var hostedBrowserOn = map[string]hostedBrowserOnItem{
	"en": {
		Pictures:  "After each action a taf takes on a site, a picture of the page is kept, never of a page that pays, and never while a card, password or code field is filled.",
		Downloads: "Files the taf downloads there are kept.",
		Kept:      "They're encrypted for that connection, never sent to our AI provider, and only the people who manage your account's tafs can open them, from the taf's Record. They're deleted after 30 days, or sooner when you disconnect it.",
		Health:    "To warn you before a saved sign-in stops working, we open one page of that site with it, at most once a day, and keep only whether you were still signed in and when that sign-in ends. We never sign in for you.",
	},
	"de": {
		Pictures:  "Nach jeder Aktion, die ein taf auf einer Website ausführt, wird ein Bild der Seite aufbewahrt, nie von einer Seite, auf der bezahlt wird, und nie, solange ein Karten-, Passwort- oder Codefeld ausgefüllt ist.",
		Downloads: "Dateien, die der taf dort herunterlädt, werden aufbewahrt.",
		Kept:      "Sie werden verschlüsselt für diese Verbindung aufbewahrt, nie an unseren KI-Anbieter gesendet, und nur die Personen, die die tafs deines Kontos verwalten, können sie öffnen, im Protokoll des tafs. Sie werden nach 30 Tagen gelöscht, oder früher, wenn du die Verbindung trennst.",
		Health:    "Um dich zu warnen, bevor eine gespeicherte Anmeldung nicht mehr funktioniert, öffnen wir damit höchstens einmal am Tag eine Seite dieser Website und behalten nur, ob du noch angemeldet warst und wann diese Anmeldung endet. Wir melden dich nie selbst an.",
	},
	"es": {
		Pictures:  "Tras cada acción que un taf hace en un sitio, se guarda una imagen de la página, nunca de una página de pago, y nunca mientras haya un campo de tarjeta, contraseña o código relleno.",
		Downloads: "Los archivos que el taf descarga allí se guardan.",
		Kept:      "Se guardan cifrados para esa conexión, nunca se envían a nuestro proveedor de IA, y solo las personas que gestionan los tafs de tu cuenta pueden abrirlos, desde el Registro del taf. Se eliminan a los 30 días, o antes si la desconectas.",
		Health:    "Para avisarte antes de que un inicio de sesión guardado deje de funcionar, abrimos con él una página de ese sitio, como mucho una vez al día, y solo guardamos si seguías con la sesión iniciada y cuándo termina ese inicio de sesión. Nunca iniciamos sesión por ti.",
	},
	"fr": {
		Pictures:  "Après chaque action qu'un taf effectue sur un site, une image de la page est conservée, jamais d'une page de paiement, et jamais pendant qu'un champ de carte, de mot de passe ou de code est rempli.",
		Downloads: "Les fichiers que le taf y télécharge sont conservés.",
		Kept:      "Ils sont chiffrés pour cette connexion, jamais envoyés à notre fournisseur d'IA, et seules les personnes qui gèrent les tafs de votre compte peuvent les ouvrir, depuis le Registre du taf. Ils sont supprimés au bout de 30 jours, ou plus tôt si vous la déconnectez.",
		Health:    "Pour vous prévenir avant qu'une identification enregistrée sur un site ne fonctionne plus, nous ouvrons avec elle une page de ce site, au plus une fois par jour, et ne gardons que le fait que vous étiez encore connecté et la date de fin de cette identification. Nous ne nous connectons jamais à votre place.",
	},
	"it": {
		Pictures:  "Dopo ogni azione che un taf compie su un sito, viene conservata un'immagine della pagina, mai di una pagina di pagamento, e mai mentre è compilato un campo di carta, password o codice.",
		Downloads: "I file che il taf scarica lì vengono conservati.",
		Kept:      "Sono conservati cifrati per quella connessione, mai inviati al nostro fornitore di IA, e solo le persone che gestiscono i tafs del tuo account possono aprirli, dal Registro del taf. Vengono eliminati dopo 30 giorni, o prima se la scolleghi.",
		Health:    "Per avvisarti prima che un accesso salvato smetta di funzionare, apriamo con esso una pagina di quel sito, al massimo una volta al giorno, e conserviamo solo se avevi ancora effettuato l'accesso e quando quell'accesso scade. Non accediamo mai al posto tuo.",
	},
	"nl": {
		Pictures:  "Na elke actie die een taf op een site uitvoert, wordt een afbeelding van de pagina bewaard, nooit van een pagina waarop wordt betaald, en nooit terwijl een kaart-, wachtwoord- of codeveld is ingevuld.",
		Downloads: "Bestanden die de taf daar downloadt, worden bewaard.",
		Kept:      "Ze worden versleuteld bewaard voor die koppeling, nooit naar onze AI-aanbieder gestuurd, en alleen de mensen die de tafs van je account beheren, kunnen ze openen, vanuit het Logboek van de taf. Ze worden na 30 dagen verwijderd, of eerder als je die koppeling loskoppelt.",
		Health:    "Om je te waarschuwen voordat een opgeslagen login niet meer werkt, openen we er hoogstens één keer per dag één pagina van die site mee, en bewaren we alleen of je nog ingelogd was en wanneer die login afloopt. We loggen nooit voor je in.",
	},
	"pl": {
		Pictures:  "Po każdej czynności, którą taf wykona na stronie, zachowywany jest obraz strony, nigdy strony, na której się płaci, i nigdy, gdy wypełnione jest pole karty, hasła lub kodu.",
		Downloads: "Pliki, które taf tam pobierze, są przechowywane.",
		Kept:      "Są przechowywane zaszyfrowane dla tego połączenia, nigdy nie trafiają do naszego dostawcy AI, a otworzyć je mogą tylko osoby zarządzające tafami Twojego konta, w Rejestrze tafa. Są usuwane po 30 dniach albo wcześniej, gdy rozłączysz to połączenie.",
		Health:    "Aby ostrzec Cię, zanim zapisane logowanie przestanie działać, otwieramy z nim jedną stronę tej witryny, najwyżej raz dziennie, i zachowujemy tylko to, czy było nadal aktywne i kiedy wygasa. Nigdy nie logujemy się za Ciebie.",
	},
	"pt": {
		Pictures:  "Após cada ação que um taf faz num site, é guardada uma imagem da página, nunca de uma página de pagamento, e nunca enquanto um campo de cartão, palavra-passe ou código está preenchido.",
		Downloads: "Os ficheiros que o taf aí descarrega são guardados.",
		Kept:      "São guardados cifrados para essa ligação, nunca são enviados ao nosso fornecedor de IA, e só as pessoas que gerem os tafs da sua conta os podem abrir, a partir do Registo do taf. São apagados ao fim de 30 dias, ou antes, se a desligar.",
		Health:    "Para o avisar antes de um início de sessão guardado deixar de funcionar, abrimos com ele uma página desse site, no máximo uma vez por dia, e guardamos apenas se a sessão ainda estava iniciada e quando termina. Nunca iniciamos sessão por si.",
	},
	"pt-br": {
		Pictures:  "Após cada ação que um taf faz em um site, uma imagem da página é guardada, nunca de uma página de pagamento, e nunca enquanto um campo de cartão, senha ou código estiver preenchido.",
		Downloads: "Os arquivos que o taf baixa ali são guardados.",
		Kept:      "Eles são guardados criptografados para essa conexão, nunca são enviados ao nosso provedor de IA, e só as pessoas que gerenciam os tafs da sua conta podem abri-los, pelo Registro do taf. São apagados após 30 dias, ou antes, se você a desconectar.",
		Health:    "Para avisar você antes que um login salvo pare de funcionar, abrimos com ele uma página desse site, no máximo uma vez por dia, e guardamos apenas se você ainda estava conectado e quando esse login expira. Nunca fazemos login por você.",
	},
	"ko": {
		Pictures:  "taf가 사이트에서 작업을 하나 마칠 때마다 페이지 이미지가 보관되지만, 결제하는 페이지는 보관되지 않으며 카드·비밀번호·코드 필드가 채워져 있는 동안에도 보관되지 않습니다.",
		Downloads: "taf가 그곳에서 다운로드한 파일은 보관됩니다.",
		Kept:      "이 항목은 해당 연결에 맞춰 암호화되어 보관되고, AI 제공업체에 전송되지 않으며, taf의 기록에서 계정의 taf를 관리하는 사람만 열 수 있습니다. 30일 후에 삭제되며, 연결을 해제하면 그보다 일찍 삭제됩니다.",
		Health:    "저장된 로그인이 작동을 멈추기 전에 알려 드리기 위해, 그 로그인으로 해당 사이트의 페이지 하나를 하루에 최대 한 번 열고, 아직 로그인되어 있었는지와 그 로그인이 언제 끝나는지만 보관합니다. 사용자를 대신해 로그인하는 일은 없습니다.",
	},
	"ja": {
		Pictures:  "tafがサイトで操作を1つ行うたびに、ページの画像が保管されます。支払いを行うページや、カード、パスワード、コードの項目が入力されている間の画像は保管されません。",
		Downloads: "tafがそこでダウンロードしたファイルは保管されます。",
		Kept:      "これらはその接続専用に暗号化して保管され、AIプロバイダーに送られることはなく、tafの記録から、アカウントのtafを管理する人だけが開けます。30日後に削除され、接続を解除するとそれより早く削除されます。",
		Health:    "保存したログインが使えなくなる前にお知らせするため、そのログインでサイトのページを1つ、1日に最大1回開き、まだログインしていたかどうかとそのログインの有効期限だけを保管します。あなたの代わりにログインすることはありません。",
	},
	"et": {
		Pictures:  "Pärast iga toimingut, mille taf saidil teeb, säilitatakse lehest pilt, mitte kunagi maksmise lehest ega ajal, mil kaardi-, parooli- või koodiväli on täidetud.",
		Downloads: "Failid, mille taf seal alla laadib, säilitatakse.",
		Kept:      "Neid hoitakse selle ühenduse jaoks krüpteeritult, neid ei saadeta kunagi meie tehisintellekti teenusepakkujale ja avada saavad neid ainult need, kes haldavad teie konto tafe, tafi Logist. Need kustutatakse 30 päeva pärast või varem, kui ühenduse katkestate.",
		Health:    "Et teid hoiatada enne, kui salvestatud sisselogimine enam ei tööta, avame sellega selle saidi ühe lehe, kõige rohkem kord päevas, ja säilitame ainult selle, kas olite veel sisse logitud ja millal see sisselogimine lõpeb. Me ei logi kunagi teie eest sisse.",
	},
	"lv": {
		Pictures:  "Pēc katras darbības, ko taf veic vietnē, tiek saglabāts lapas attēls, nekad ne no lapas, kurā maksā, un nekad, kamēr ir aizpildīts kartes, paroles vai koda lauks.",
		Downloads: "Faili, ko taf tur lejupielādē, tiek saglabāti.",
		Kept:      "Tie tiek glabāti šifrēti šim savienojumam, nekad netiek sūtīti mūsu MI pakalpojuma sniedzējam, un atvērt tos var tikai tie, kas pārvalda jūsu konta taf, taf Žurnālā. Tie tiek dzēsti pēc 30 dienām vai agrāk, kad to atvienojat.",
		Health:    "Lai jūs brīdinātu, pirms saglabātā pierakstīšanās vairs nedarbojas, mēs ar to atveram vienu šīs vietnes lapu, ne biežāk kā reizi dienā, un saglabājam tikai to, vai tā vēl darbojās un kad tā beidzas. Mēs nekad nepierakstāmies jūsu vietā.",
	},
	"el": {
		Pictures:  "Μετά από κάθε ενέργεια που κάνει ένα taf σε έναν ιστότοπο, φυλάσσεται μια εικόνα της σελίδας, ποτέ μιας σελίδας πληρωμής, και ποτέ όσο είναι συμπληρωμένο ένα πεδίο κάρτας, κωδικού πρόσβασης ή κωδικού.",
		Downloads: "Τα αρχεία που κατεβάζει εκεί το taf φυλάσσονται.",
		Kept:      "Φυλάσσονται κρυπτογραφημένα για αυτή τη σύνδεση, δεν στέλνονται ποτέ στον πάροχο τεχνητής νοημοσύνης μας, και μόνο όσοι διαχειρίζονται τα tafs του λογαριασμού σας μπορούν να τα ανοίξουν, από το Ιστορικό του taf. Διαγράφονται μετά από 30 ημέρες, ή νωρίτερα αν την αποσυνδέσετε.",
		Health:    "Για να σας προειδοποιήσουμε πριν μια αποθηκευμένη είσοδος σταματήσει να λειτουργεί, ανοίγουμε με αυτήν μία σελίδα του ιστότοπου, το πολύ μία φορά την ημέρα, και κρατάμε μόνο αν ήσασταν ακόμη συνδεδεμένοι και πότε λήγει αυτή η είσοδος. Δεν συνδεόμαστε ποτέ εκ μέρους σας.",
	},
	"lt": {
		Pictures:  "Po kiekvieno veiksmo, kurį taf atlieka svetainėje, išsaugomas puslapio vaizdas, bet niekada ne mokėjimo puslapio ir niekada, kol užpildytas kortelės, slaptažodžio ar kodo laukas.",
		Downloads: "Failai, kuriuos taf ten atsisiunčia, išsaugomi.",
		Kept:      "Jie saugomi užšifruoti tam ryšiui, niekada nesiunčiami mūsų DI paslaugų teikėjui, ir atidaryti juos gali tik tie, kurie tvarko jūsų paskyros taf, taf Žurnale. Jie ištrinami po 30 dienų arba anksčiau, kai ryšį atjungiate.",
		Health:    "Kad galėtume įspėti jus anksčiau, nei išsaugotas prisijungimas nustos veikti, juo atidarome vieną tos svetainės puslapį, ne dažniau kaip kartą per dieną, ir išsaugome tik tai, ar prisijungimas dar veikė ir kada jis baigiasi. Niekada neprisijungiame už jus.",
	},
	"cs": {
		Pictures:  "Po každé akci, kterou taf na webu provede, se uchová obrázek stránky, nikdy ne stránky, na které se platí, a nikdy, dokud je vyplněné pole karty, hesla nebo kódu.",
		Downloads: "Soubory, které tam taf stáhne, se uchovávají.",
		Kept:      "Uchovávají se šifrované pro toto připojení, nikdy se neposílají našemu poskytovateli AI a otevřít je mohou jen lidé, kteří spravují tafy vašeho účtu, v Záznamu tafu. Smažou se po 30 dnech, nebo dříve, když připojení odpojíte.",
		Health:    "Abychom vás varovali dřív, než uložené přihlášení přestane fungovat, otevřeme s ním jednu stránku toho webu, nejvýš jednou denně, a uchováme jen to, zda přihlášení ještě platilo a kdy končí. Nikdy se za vás nepřihlašujeme.",
	},
	"sk": {
		Pictures:  "Po každej akcii, ktorú taf na webe vykoná, sa uchová obrázok stránky, nikdy nie stránky, na ktorej sa platí, a nikdy, kým je vyplnené pole karty, hesla alebo kódu.",
		Downloads: "Súbory, ktoré tam taf stiahne, sa uchovávajú.",
		Kept:      "Uchovávajú sa šifrované pre toto pripojenie, nikdy sa neposielajú nášmu poskytovateľovi AI a otvoriť ich môžu len ľudia, ktorí spravujú tafy vášho účtu, v Zázname tafu. Vymažú sa po 30 dňoch alebo skôr, keď pripojenie odpojíte.",
		Health:    "Aby sme vás upozornili skôr, než uložené prihlásenie prestane fungovať, otvoríme s ním jednu stránku toho webu, najviac raz denne, a uchováme len to, či prihlásenie ešte platilo a kedy sa končí. Nikdy sa za vás neprihlasujeme.",
	},
	"sl": {
		Pictures:  "Po vsakem dejanju, ki ga taf opravi na spletnem mestu, se shrani slika strani, nikoli strani, na kateri se plačuje, in nikoli, dokler je izpolnjeno polje za kartico, geslo ali kodo.",
		Downloads: "Datoteke, ki jih taf tam prenese, se hranijo.",
		Kept:      "Hranijo se šifrirane za to povezavo, nikoli se ne pošiljajo našemu ponudniku UI, odprejo pa jih lahko samo osebe, ki upravljajo tafe vašega računa, v Dnevniku tafa. Izbrišejo se po 30 dneh ali prej, ko povezavo prekinete.",
		Health:    "Da vas opozorimo, preden shranjena prijava preneha delovati, z njo odpremo eno stran tega spletnega mesta, največ enkrat na dan, in hranimo samo to, ali je prijava še veljala in kdaj poteče. Nikoli se ne prijavimo namesto vas.",
	},
	"hu": {
		Pictures:  "Minden művelet után, amelyet egy taf egy webhelyen végez, megőrzünk egy képet az oldalról, de soha nem fizetési oldalról, és soha, amíg egy kártya-, jelszó- vagy kódmező ki van töltve.",
		Downloads: "A taf által ott letöltött fájlokat megőrizzük.",
		Kept:      "Ezeket titkosítva, ehhez a kapcsolathoz őrizzük, soha nem küldjük el az MI-szolgáltatónknak, és csak azok nyithatják meg őket, akik a fiókja tafjait kezelik, a taf Naplójából. 30 nap után töröljük őket, vagy korábban, ha a kapcsolatot bontja.",
		Health:    "Hogy figyelmeztessük, mielőtt egy mentett bejelentkezés megszűnik működni, napi legfeljebb egyszer megnyitjuk vele a webhely egyik oldalát, és csak azt őrizzük meg, hogy még érvényes volt-e a bejelentkezés, és mikor jár le. Soha nem jelentkezünk be Ön helyett.",
	},
	"ro": {
		Pictures:  "După fiecare acțiune pe care un taf o face pe un site, se păstrează o imagine a paginii, niciodată a unei pagini de plată și niciodată cât timp un câmp de card, parolă sau cod este completat.",
		Downloads: "Fișierele pe care taf-ul le descarcă acolo sunt păstrate.",
		Kept:      "Sunt păstrate criptate pentru acea conexiune, nu sunt trimise niciodată furnizorului nostru de IA și doar persoanele care gestionează tafurile contului dumneavoastră le pot deschide, din Jurnalul taf-ului. Sunt șterse după 30 de zile sau mai devreme, când o deconectați.",
		Health:    "Ca să vă avertizăm înainte ca o autentificare salvată să nu mai funcționeze, deschidem cu ea o singură pagină a acelui site, cel mult o dată pe zi, și păstrăm doar dacă autentificarea mai era valabilă și când expiră. Nu ne autentificăm niciodată în locul dumneavoastră.",
	},
	"bg": {
		Pictures:  "След всяко действие, което taf извършва в сайт, се пази изображение на страницата, никога на страница за плащане и никога, докато е попълнено поле за карта, парола или код.",
		Downloads: "Файловете, които taf изтегля там, се пазят.",
		Kept:      "Пазят се шифровани за тази връзка, никога не се изпращат на нашия доставчик на ИИ и само хората, които управляват tafs на вашия акаунт, могат да ги отворят, от Дневника на taf. Изтриват се след 30 дни или по-рано, когато прекъснете връзката.",
		Health:    "За да ви предупредим, преди запазен вход да спре да работи, отваряме с него една страница от сайта, най-много веднъж на ден, и пазим само дали входът още е бил валиден и кога изтича. Никога не влизаме вместо вас.",
	},
	"hr": {
		Pictures:  "Nakon svake radnje koju taf obavi na web-mjestu čuva se slika stranice, nikad stranice na kojoj se plaća i nikad dok je ispunjeno polje kartice, lozinke ili koda.",
		Downloads: "Čuvaju se datoteke koje taf ondje preuzme.",
		Kept:      "Čuvaju se šifrirane za tu vezu, nikad se ne šalju našem pružatelju umjetne inteligencije, a otvoriti ih mogu samo osobe koje upravljaju tafovima vašeg računa, u Zapisniku tafa. Brišu se nakon 30 dana ili ranije, kad prekinete vezu.",
		Health:    "Da bismo vas upozorili prije nego što spremljena prijava prestane raditi, njome otvaramo jednu stranicu tog web-mjesta, najviše jednom dnevno, i čuvamo samo je li prijava još vrijedila i kad istječe. Nikad se ne prijavljujemo umjesto vas.",
	},
	"dz": {
		Pictures:  "taf གིས་ ཡིག་ཐོག་ནང་ བྱ་བ་རེ་རེ་འབད་ཚར་བའི་ཤུལ་ལས་ ཤོག་ལེབ་ཀྱི་པར་གཅིག་ བཞགཔ་ཨིན། དངུལ་སྤྲོད་པའི་ཤོག་ལེབ་ཀྱི་པར་ ནམ་ཡང་མི་བཞག་ ཤོག་བྱང་ གསང་ཚིག་ ཡང་ན་ ཨང་རྟགས་ཀྱི་ས་སྒོ་ བཀང་སྟེ་ཡོད་པའི་སྐབས་ཡང་ ནམ་ཡང་མི་བཞག",
		Downloads: "taf གིས་ དེ་ཁར་ ཕབ་ལེན་འབད་མི་ཡིག་སྣོད་ཚུ་ བཞགཔ་ཨིན།",
		Kept:      "དེ་ཚུ་ མཐུད་ལམ་དེའི་དོན་ལུ་ གསང་བཟོ་འབད་དེ་བཞགཔ་ཨིན་ནི་དང་ ང་བཅས་ཀྱི་ AI བྱིན་མི་ལུ་ ནམ་ཡང་མི་གཏང་། taf གི་ཐོ་བཀོད་ནང་ལས་ ཁྱེད་ཀྱི་རྩིས་ཐོའི་ taf ཚུ་ འཛིན་སྐྱོང་འཐབ་མི་ཚུ་གིས་རྐྱངམ་ཅིག་ ཁ་ཕྱེ་ཚུགས། དེ་ཚུ་ ཉིན་གྲངས་ ༣༠ གི་ཤུལ་ལས་ ཡང་ན་ ཁྱེད་ཀྱིས་མཐུད་ལམ་བཏོན་པའི་སྐབས་ དེ་ཧེ་མ་ར་ བཏོན་གཏང་འོང་།",
		Health:    "ཡིག་ཐོག་ལུ་ནང་བསྐྱོད་བཞག་མི་དེ་ ལཱ་མ་འབད་བའི་ཧེ་མ་ ཁྱེད་ལུ་ ཉེན་བརྡ་བྱིན་ནིའི་དོན་ལུ་ ང་བཅས་ཀྱིས་ དེ་གིས་ ཡིག་ཐོག་དེའི་ཤོག་ལེབ་གཅིག་ ཉིནམ་རེ་ལུ་ ཚར་གཅིག་ལས་མ་བཞག་པར་ ཁ་ཕྱེཝ་ཨིན། ནང་བསྐྱོད་དེ་ ད་ལྟོ་ཡང་ནུས་ཅན་ཨིན་ན་མེན་ན་དང་ ནམ་རྫོགས་ནི་ཨིན་ན་ དེ་རྐྱངམ་ཅིག་ བཞགཔ་ཨིན། ང་བཅས་ཀྱིས་ ཁྱེད་ཀྱི་ཚབ་ལུ་ ནམ་ཡང་ནང་བསྐྱོད་མི་འབད།",
	},
	"dv": {
		Pictures:  "taf އިން ސައިޓެއްގައި ކުރާ ކޮންމެ އަމަލަކަށް ފަހު ޕޭޖުގެ ފޮޓޯއެއް ރައްކާކުރެވޭ، އެކަމަކު ފައިސާ ދައްކާ ޕޭޖެއްގެ ފޮޓޯއެއް ދުވަހަކުވެސް ނޫން، އަދި ކާޑު، ޕާސްވޯޑު ނުވަތަ ކޯޑު ފީލްޑެއް ފުރިފައިވާ ހިނދު ވެސް ދުވަހަކުވެސް ނޫން.",
		Downloads: "taf އިން އެތަނުން ޑައުންލޯޑްކުރާ ފައިލްތައް ރައްކާކުރެވޭ.",
		Kept:      "އެތަކެތި އެ ކަނެކްޝަނަށް އެންކްރިޕްޓްކޮށް ރައްކާކުރެވޭ، އަޅުގަނޑުމެންގެ AI ފޯރުކޮށްދޭ ފަރާތަށް ދުވަހަކުވެސް ނުފޮނުވޭ، އަދި taf ގެ ރެކޯޑުން އެތަކެތި ހުޅުވޭނީ ހަމައެކަނި ތިބާގެ އެކައުންޓުގެ taf ތައް ހިންގާ މީހުންނަށް. އެތަކެތި 30 ދުވަސް ފަހުން، ނުވަތަ ތިބާ ކަނެކްޝަން ކަނޑާލުމުން އެއަށް ކުރިން، ފޮހެލެވޭ.",
		Health:    "ރައްކާކުރެވިފައިވާ ސައިން އިނެއް މަސައްކަތް ނުކުރާ ވުމުގެ ކުރިން ތިބާއަށް އިންޒާރުދިނުމަށް، އެ ސައިން އިން ބޭނުންކޮށް އެ ސައިޓުގެ އެއް ޕޭޖް، ދުވާލަކު އެންމެ ގިނަވެގެން އެއް ފަހަރު ހުޅުވަމެވެ، އަދި ރައްކާކުރަނީ ސައިން އިން އަދިވެސް ޞައްޙަތޯ އަދި އެ ނިމޭނީ ކޮން އިރަކުތޯ އެކަނި. ތިބާގެ ބަދަލުގައި ދުވަހަކުވެސް އަޅުގަނޑުމެން ސައިން އިން ނުކުރަމެވެ.",
	},
	"tg": {
		Pictures:  "Пас аз ҳар амале, ки taf дар сомона иҷро мекунад, тасвири саҳифа нигоҳ дошта мешавад, вале ҳеҷ гоҳ тасвири саҳифаи пардохт ва ҳеҷ гоҳ ҳангоме ки майдони корт, парол ё код пур аст.",
		Downloads: "Файлҳое, ки taf дар он ҷо зеркашӣ мекунад, нигоҳ дошта мешаванд.",
		Kept:      "Онҳо рамзгузорӣшуда барои ҳамон пайваст нигоҳ дошта мешаванд, ҳеҷ гоҳ ба провайдери AI-и мо фиристода намешаванд ва онҳоро танҳо касоне, ки taf-ҳои ҳисоби шуморо идора мекунанд, аз Сабти taf кушода метавонанд. Онҳо пас аз 30 рӯз ё барвақттар, вақте шумо пайвастро қатъ мекунед, нест карда мешаванд.",
		Health:    "Барои он ки шуморо пеш аз аз кор мондани воридшавии нигоҳдошташуда огоҳ кунем, бо он як саҳифаи ҳамон сомонаро на бештар аз як бор дар як рӯз мекушоем ва танҳо он чиро нигоҳ медорем, ки воридшавӣ ҳанӯз эътибор дошт ё не ва кай ба охир мерасад. Мо ҳеҷ гоҳ ба ҷои шумо ворид намешавем.",
	},
	"tk": {
		Pictures:  "Taf-yň sahypada eden her hereketinden soň sahypanyň suraty saklanýar, töleg sahypasynyňky hiç haçan saklanmaýar, kart, parol ýa-da kod meýdançasy doldurylan wagty hem hiç haçan saklanmaýar.",
		Downloads: "Taf-yň ol ýerde göçürip alan faýllary saklanýar.",
		Kept:      "Olar şol baglanyşyk üçin şifrlenip saklanýar, hiç haçan AI üpjün edijimize iberilmeýär we olary diňe hasabyňyzyň taf-laryny dolandyrýan adamlar taf-yň Ýazgysyndan açyp bilýär. Olar 30 günden soň ýa-da baglanyşygy ondan öň aýyranyňyzda pozulýar.",
		Health:    "Ýatda saklanan giriş işlemesini bes etmezinden öň sizi duýduryp bilmek üçin, onuň bilen şol saýtyň bir sahypasyny günde iň köp bir gezek açýarys we diňe girişiň entek işleýändigini we haçan gutarýandygyny saklaýarys. Biz hiç haçan siziň ýeriňize girmeýäris.",
	},
	"ur": {
		Pictures:  "taf کسی سائٹ پر جو بھی کارروائی کرتا ہے، اس کے بعد صفحے کی ایک تصویر رکھی جاتی ہے، لیکن ادائیگی والے صفحے کی کبھی نہیں، اور جب کارڈ، پاس ورڈ یا کوڈ کا خانہ بھرا ہو تب بھی کبھی نہیں۔",
		Downloads: "taf وہاں جو فائلیں ڈاؤن لوڈ کرتا ہے، وہ رکھی جاتی ہیں۔",
		Kept:      "یہ اسی کنکشن کے لیے انکرپٹ کر کے رکھی جاتی ہیں، کبھی ہمارے AI فراہم کنندہ کو نہیں بھیجی جاتیں، اور انہیں صرف وہ لوگ taf کے ریکارڈ سے کھول سکتے ہیں جو آپ کے اکاؤنٹ کے tafs سنبھالتے ہیں۔ یہ 30 دن بعد حذف ہو جاتی ہیں، یا اس سے پہلے، جب آپ کنکشن منقطع کرتے ہیں۔",
		Health:    "محفوظ سائن اِن کے کام کرنا بند کرنے سے پہلے آپ کو خبردار کرنے کے لیے، ہم اس کے ذریعے اس سائٹ کا ایک صفحہ، دن میں زیادہ سے زیادہ ایک بار، کھولتے ہیں، اور صرف یہ رکھتے ہیں کہ سائن اِن ابھی تک درست تھا یا نہیں اور یہ کب ختم ہوتا ہے۔ ہم کبھی آپ کی جگہ سائن اِن نہیں کرتے۔",
	},
	"hi": {
		Pictures:  "taf किसी साइट पर जो भी कार्रवाई करता है, उसके बाद पेज की एक तस्वीर रखी जाती है, लेकिन भुगतान वाले पेज की कभी नहीं, और जब कार्ड, पासवर्ड या कोड फ़ील्ड भरा हो तब भी कभी नहीं।",
		Downloads: "taf वहाँ जो फ़ाइलें डाउनलोड करता है, वे रखी जाती हैं।",
		Kept:      "ये उसी कनेक्शन के लिए एन्क्रिप्ट करके रखी जाती हैं, कभी हमारे AI प्रदाता को नहीं भेजी जातीं, और इन्हें सिर्फ़ वे लोग taf के रिकॉर्ड से खोल सकते हैं जो आपके खाते के taf संभालते हैं। ये 30 दिन बाद मिटा दी जाती हैं, या उससे पहले, जब आप कनेक्शन हटा देते हैं।",
		Health:    "सहेजा गया साइन-इन काम करना बंद करे, उससे पहले आपको चेतावनी देने के लिए हम उससे उस साइट का एक पेज, दिन में ज़्यादा से ज़्यादा एक बार, खोलते हैं, और सिर्फ़ यह रखते हैं कि साइन-इन अब भी मान्य था या नहीं और वह कब ख़त्म होता है। हम आपकी ओर से कभी साइन इन नहीं करते।",
	},
	"ta": {
		Pictures:  "ஒரு தளத்தில் taf செய்யும் ஒவ்வொரு செயலுக்குப் பிறகும் பக்கத்தின் ஒரு படம் வைக்கப்படும்; பணம் செலுத்தும் பக்கத்தின் படம் ஒருபோதும் இல்லை, அட்டை, கடவுச்சொல் அல்லது குறியீட்டுப் புலம் நிரப்பப்பட்டிருக்கும்போதும் ஒருபோதும் இல்லை.",
		Downloads: "taf அங்கே பதிவிறக்கும் கோப்புகள் வைக்கப்படும்.",
		Kept:      "அவை அந்த இணைப்புக்காக மறையாக்கம் செய்து வைக்கப்படும், எங்கள் AI வழங்குநருக்கு ஒருபோதும் அனுப்பப்படாது, taf-இன் பதிவிலிருந்து உங்கள் கணக்கின் tafகளை நிர்வகிப்பவர்களால் மட்டுமே அவற்றைத் திறக்க முடியும். அவை 30 நாட்களுக்குப் பிறகு நீக்கப்படும், அல்லது நீங்கள் இணைப்பைத் துண்டிக்கும்போது அதற்கு முன்பே.",
		Health:    "சேமித்த உள்நுழைவு வேலை செய்வதை நிறுத்தும் முன் உங்களை எச்சரிக்க, அதைக் கொண்டு அந்தத் தளத்தின் ஒரு பக்கத்தை நாளுக்கு அதிகபட்சம் ஒருமுறை திறக்கிறோம், உள்நுழைவு இன்னும் செல்லுபடியானதா, அது எப்போது முடிகிறது என்பதை மட்டுமே வைக்கிறோம். உங்களுக்குப் பதிலாக நாங்கள் ஒருபோதும் உள்நுழைவதில்லை.",
	},
	"si": {
		Pictures:  "taf අඩවියක කරන සෑම ක්‍රියාවකටම පසු පිටුවේ රූපයක් තබා ගනී, නමුත් ගෙවීම් පිටුවක එකක් කිසිදා නොවේ, කාඩ්පත්, මුරපද හෝ කේත ක්ෂේත්‍රයක් පුරවා ඇති විට ද කිසිදා නොවේ.",
		Downloads: "taf එහි බාගන්නා ගොනු තබා ගනී.",
		Kept:      "ඒවා එම සම්බන්ධතාවය සඳහා සංකේතනය කර තබා ගන්නා අතර, කිසිදා අපගේ AI සපයන්නා වෙත නොයවයි, ඒවා taf හි වාර්තාවෙන් විවෘත කළ හැක්කේ ඔබගේ ගිණුමේ taf කළමනාකරණය කරන අයට පමණි. ඒවා දින 30කට පසු, නැතහොත් ඔබ සම්බන්ධතාවය විසන්ධි කළ විට ඊට පෙර, මකා දමයි.",
		Health:    "සුරැකි පිවිසුමක් ක්‍රියා කිරීම නවතින්නට පෙර ඔබට අනතුරු ඇඟවීමට, අපි එයින් එම අඩවියේ එක් පිටුවක් දිනකට උපරිම වශයෙන් එක් වරක් විවෘත කරන අතර, පිවිසුම තවමත් වලංගු දැයි සහ එය අවසන් වන්නේ කවදාදැයි පමණක් තබා ගනිමු. අපි කිසිදා ඔබ වෙනුවෙන් පිවිසෙන්නේ නැත.",
	},
	"lo": {
		Pictures:  "ຫຼັງການກະທຳແຕ່ລະຄັ້ງທີ່ taf ເຮັດໃນເວັບໄຊ ຈະມີການເກັບຮູບຂອງໜ້ານັ້ນໄວ້ ແຕ່ຈະບໍ່ເກັບຮູບໜ້າທີ່ຈ່າຍເງິນ ແລະ ຈະບໍ່ເກັບໃນຂະນະທີ່ຊ່ອງບັດ, ລະຫັດຜ່ານ ຫຼື ລະຫັດຖືກປ້ອນຂໍ້ມູນໄວ້.",
		Downloads: "ໄຟລ໌ທີ່ taf ດາວໂຫຼດຢູ່ບ່ອນນັ້ນຈະຖືກເກັບໄວ້.",
		Kept:      "ສິ່ງເຫຼົ່ານີ້ຖືກເກັບແບບເຂົ້າລະຫັດສຳລັບການເຊື່ອມຕໍ່ນັ້ນ, ບໍ່ເຄີຍສົ່ງໄປຫາຜູ້ໃຫ້ບໍລິການ AI ຂອງພວກເຮົາ, ແລະ ມີພຽງຜູ້ທີ່ຈັດການ taf ຂອງບັນຊີທ່ານທີ່ເປີດໄດ້ຈາກບັນທຶກຂອງ taf. ສິ່ງເຫຼົ່ານີ້ຈະຖືກລຶບຫຼັງ 30 ວັນ ຫຼື ໄວກວ່ານັ້ນເມື່ອທ່ານຕັດການເຊື່ອມຕໍ່.",
		Health:    "ເພື່ອເຕືອນທ່ານກ່ອນທີ່ການເຂົ້າສູ່ລະບົບທີ່ບັນທຶກໄວ້ຈະໃຊ້ບໍ່ໄດ້ ພວກເຮົາໃຊ້ມັນເປີດໜ້າໜຶ່ງຂອງເວັບໄຊນັ້ນ ບໍ່ເກີນມື້ລະເທື່ອ ແລະ ເກັບໄວ້ພຽງວ່າການເຂົ້າສູ່ລະບົບຍັງໃຊ້ໄດ້ຢູ່ບໍ່ ແລະ ຈະໝົດອາຍຸເມື່ອໃດ. ພວກເຮົາບໍ່ເຄີຍເຂົ້າສູ່ລະບົບແທນທ່ານ.",
	},
	"km": {
		Pictures:  "បន្ទាប់ពីសកម្មភាពនីមួយៗដែល taf ធ្វើលើគេហទំព័រ រូបភាពនៃទំព័រនោះត្រូវបានរក្សាទុក ប៉ុន្តែមិនដែលរក្សាទុករូបភាពទំព័របង់ប្រាក់ ហើយក៏មិនដែលរក្សាទុកពេលវាលកាត ពាក្យសម្ងាត់ ឬកូដត្រូវបានបំពេញដែរ។",
		Downloads: "ឯកសារដែល taf ទាញយកនៅទីនោះត្រូវបានរក្សាទុក។",
		Kept:      "វាត្រូវបានរក្សាទុកដោយអ៊ិនគ្រីបសម្រាប់ការតភ្ជាប់នោះ មិនដែលផ្ញើទៅអ្នកផ្ដល់ AI របស់យើងទេ ហើយមានតែអ្នកដែលគ្រប់គ្រង taf នៃគណនីរបស់អ្នកទេដែលអាចបើកវាបានពីកំណត់ត្រារបស់ taf។ វាត្រូវបានលុបបន្ទាប់ពី 30 ថ្ងៃ ឬលឿនជាងនេះនៅពេលអ្នកផ្ដាច់ការតភ្ជាប់។",
		Health:    "ដើម្បីព្រមានអ្នកមុនពេលការចូលដែលបានរក្សាទុកឈប់ដំណើរការ យើងប្រើវាដើម្បីបើកទំព័រមួយនៃគេហទំព័រនោះ យ៉ាងច្រើនម្ដងក្នុងមួយថ្ងៃ ហើយរក្សាទុកតែថាតើការចូលនៅតែមានសុពលភាព និងពេលណាវាផុតកំណត់ប៉ុណ្ណោះ។ យើងមិនដែលចូលជំនួសអ្នកទេ។",
	},
	"ne": {
		Pictures:  "taf ले कुनै साइटमा गर्ने हरेक कार्यपछि पृष्ठको एउटा तस्बिर राखिन्छ, तर भुक्तानी गर्ने पृष्ठको कहिल्यै होइन, र कार्ड, पासवर्ड वा कोड फिल्ड भरिएको बेला पनि कहिल्यै होइन।",
		Downloads: "taf ले त्यहाँ डाउनलोड गर्ने फाइलहरू राखिन्छन्।",
		Kept:      "यिनीहरू त्यो जडानका लागि इन्क्रिप्ट गरेर राखिन्छन्, कहिल्यै हाम्रो AI प्रदायकलाई पठाइँदैनन्, र यिनलाई taf को अभिलेखबाट तपाईंको खाताका taf व्यवस्थापन गर्ने व्यक्तिहरूले मात्र खोल्न सक्छन्। यिनीहरू ३० दिनपछि मेटाइन्छन्, वा तपाईंले जडान हटाउँदा त्योभन्दा पहिले नै।",
		Health:    "सुरक्षित गरिएको साइन-इनले काम गर्न छोड्नुअघि तपाईंलाई सचेत गराउन, हामी त्यसैले त्यो साइटको एउटा पृष्ठ दिनमा बढीमा एक पटक खोल्छौं, र साइन-इन अझै मान्य थियो कि थिएन र कहिले सकिन्छ भन्ने मात्र राख्छौं। हामी तपाईंको सट्टा कहिल्यै साइन इन गर्दैनौं।",
	},
	"mn": {
		Pictures:  "Taf сайт дээр хийсэн үйлдэл бүрийн дараа хуудасны зургийг хадгална, гэхдээ төлбөрийн хуудасны зургийг хэзээ ч, карт, нууц үг, кодын талбар бөглөгдсөн үед ч хэзээ ч хадгалахгүй.",
		Downloads: "Taf тэнд татаж авсан файлууд хадгалагдана.",
		Kept:      "Тэдгээр нь тэр холболтод зориулан шифрлэгдэж хадгалагдах бөгөөд манай AI нийлүүлэгч рүү хэзээ ч илгээгдэхгүй, зөвхөн таны аккаунтын taf-уудыг удирддаг хүмүүс тэдгээрийг taf-ийн Бүртгэлээс нээж чадна. Тэдгээр нь 30 хоногийн дараа, эсвэл та холболтыг түүнээс өмнө салгавал тэр үед устгагдана.",
		Health:    "Хадгалсан нэвтрэлт ажиллахаа болихоос өмнө танд анхааруулахын тулд түүгээр тэр сайтын нэг хуудсыг өдөрт хамгийн ихдээ нэг удаа нээж, зөвхөн нэвтрэлт хүчинтэй хэвээр байсан эсэх, хэзээ дуусахыг хадгална. Бид хэзээ ч таны өмнөөс нэвтрэхгүй.",
	},
	"mk": {
		Pictures:  "По секое дејство што taf го прави на некоја веб-страница, се чува слика од страницата, никогаш од страница за плаќање и никогаш додека е пополнето поле за картичка, лозинка или код.",
		Downloads: "Се чуваат датотеките што taf ги презема таму.",
		Kept:      "Се чуваат шифрирани за таа врска, никогаш не се испраќаат до нашиот давател на ВИ, и само луѓето што управуваат со tafs на вашата сметка можат да ги отворат, од Записот на taf. Се бришат по 30 дена или порано, кога ќе ја прекинете врската.",
		Health:    "За да ве предупредиме пред зачуваната најава да престане да работи, со неа отвораме една страница од тој сајт, најмногу еднаш дневно, и чуваме само дали најавата сè уште важела и кога истекува. Никогаш не се најавуваме наместо вас.",
	},
	"ca": {
		Pictures:  "Després de cada acció que un taf fa en un lloc, es desa una imatge de la pàgina, mai d'una pàgina de pagament, i mai mentre hi ha un camp de targeta, contrasenya o codi omplert.",
		Downloads: "Els fitxers que el taf hi baixa es desen.",
		Kept:      "Es desen xifrats per a aquesta connexió, mai no s'envien al nostre proveïdor d'IA, i només les persones que gestionen els tafs del vostre compte els poden obrir, des del Registre del taf. S'eliminen al cap de 30 dies, o abans si la desconnecteu.",
		Health:    "Per avisar-vos abans que un inici de sessió desat deixi de funcionar, hi obrim una pàgina d'aquest lloc, com a màxim un cop al dia, i només desem si la sessió encara era vàlida i quan caduca. Mai no iniciem la sessió per vosaltres.",
	},
	"he": {
		Pictures:  "אחרי כל פעולה שה-taf מבצע באתר, נשמרת תמונה של הדף, אף פעם לא של דף תשלום, ואף פעם לא כששדה כרטיס, סיסמה או קוד מלא.",
		Downloads: "קבצים שה-taf מוריד שם נשמרים.",
		Kept:      "הם נשמרים מוצפנים לחיבור הזה, לעולם לא נשלחים לספק ה-AI שלנו, ורק מי שמנהל את ה-tafs בחשבון שלכם יכול לפתוח אותם, מתוך התיעוד של ה-taf. הם נמחקים אחרי 30 יום, או מוקדם יותר כשאתם מנתקים את החיבור.",
		Health:    "כדי להזהיר אתכם לפני שהתחברות שמורה תפסיק לעבוד, אנחנו פותחים בעזרתה דף אחד של האתר, לכל היותר פעם ביום, ושומרים רק אם ההתחברות עדיין הייתה בתוקף ומתי היא פגה. אנחנו אף פעם לא מתחברים במקומכם.",
	},
	"bn": {
		Pictures:  "taf কোনো সাইটে প্রতিটি কাজ করার পর পৃষ্ঠার একটি ছবি রাখা হয়, তবে পেমেন্টের পৃষ্ঠার কখনো নয়, আর কার্ড, পাসওয়ার্ড বা কোডের ঘর পূরণ থাকা অবস্থায়ও কখনো নয়।",
		Downloads: "taf সেখানে যে ফাইলগুলো ডাউনলোড করে, সেগুলো রাখা হয়।",
		Kept:      "এগুলো সেই সংযোগের জন্য এনক্রিপ্ট করে রাখা হয়, কখনো আমাদের AI প্রদানকারীর কাছে পাঠানো হয় না, এবং শুধু যাঁরা আপনার অ্যাকাউন্টের taf পরিচালনা করেন, তাঁরাই taf-এর রেকর্ড থেকে এগুলো খুলতে পারেন। এগুলো ৩০ দিন পরে মুছে ফেলা হয়, অথবা তার আগে, যখন আপনি সংযোগ বিচ্ছিন্ন করেন।",
		Health:    "সংরক্ষিত সাইন-ইন কাজ করা বন্ধ করার আগে আপনাকে সতর্ক করতে, আমরা সেটি দিয়ে ওই সাইটের একটি পৃষ্ঠা, দিনে সর্বোচ্চ একবার, খুলি, এবং শুধু রাখি সাইন-ইনটি তখনও বৈধ ছিল কিনা আর কবে শেষ হয়। আমরা কখনো আপনার হয়ে সাইন ইন করি না।",
	},
	"az": {
		Pictures:  "Taf-ın saytda etdiyi hər əməliyyatdan sonra səhifənin şəkli saxlanır, ödəniş səhifəsinin isə heç vaxt, kart, parol və ya kod sahəsi doldurulmuş olarkən də heç vaxt saxlanmır.",
		Downloads: "Taf-ın orada endirdiyi fayllar saxlanır.",
		Kept:      "Onlar həmin bağlantı üçün şifrələnmiş şəkildə saxlanır, heç vaxt AI təchizatçımıza göndərilmir və onları yalnız hesabınızın taf-larını idarə edən şəxslər taf-ın Qeydlərindən aça bilər. 30 gündən sonra və ya bağlantını ondan əvvəl kəsəndə silinir.",
		Health:    "Saxlanmış giriş işləməyi dayandırmazdan əvvəl sizi xəbərdar etmək üçün onunla həmin saytın bir səhifəsini gündə ən çox bir dəfə açırıq və yalnız girişin hələ keçərli olub-olmadığını və nə vaxt bitdiyini saxlayırıq. Heç vaxt sizin yerinizə daxil olmuruq.",
	},
	"hy": {
		Pictures:  "Կայքում taf-ի կատարած յուրաքանչյուր գործողությունից հետո պահվում է էջի պատկերը, երբեք՝ վճարման էջի, և երբեք՝ երբ քարտի, գաղտնաբառի կամ կոդի դաշտը լրացված է։",
		Downloads: "Պահվում են այն ֆայլերը, որոնք taf-ն այնտեղ ներբեռնում է։",
		Kept:      "Դրանք պահվում են գաղտնագրված այդ կապի համար, երբեք չեն ուղարկվում մեր AI մատակարարին, և դրանք կարող են բացել միայն ձեր հաշվի taf-երը կառավարողները՝ taf-ի Գրանցամատյանից։ Դրանք ջնջվում են 30 օր հետո կամ ավելի շուտ, երբ անջատում եք կապը։",
		Health:    "Որպեսզի զգուշացնենք ձեզ, նախքան պահված մուտքը կդադարի աշխատել, դրանով բացում ենք այդ կայքի մեկ էջ՝ օրական առավելագույնը մեկ անգամ, և պահում ենք միայն այն, թե արդյոք մուտքը դեռ գործում էր և երբ է այն ավարտվում։ Մենք երբեք չենք մուտք գործում ձեր փոխարեն։",
	},
	"ka": {
		Pictures:  "საიტზე taf-ის ყოველი მოქმედების შემდეგ ინახება გვერდის სურათი, მაგრამ არასოდეს — გადახდის გვერდისა და არასოდეს — როცა ბარათის, პაროლის ან კოდის ველი შევსებულია.",
		Downloads: "ინახება ფაილები, რომლებსაც taf იქ ჩამოტვირთავს.",
		Kept:      "ისინი ინახება დაშიფრული ამ კავშირისთვის, არასოდეს ეგზავნება ჩვენს AI მომწოდებელს და მათი გახსნა მხოლოდ იმ ადამიანებს შეუძლიათ, ვინც თქვენი ანგარიშის taf-ებს მართავს, taf-ის ჩანაწერიდან. ისინი იშლება 30 დღის შემდეგ ან უფრო ადრე, როცა კავშირს გათიშავთ.",
		Health:    "იმისთვის, რომ გაგაფრთხილოთ, სანამ შენახული შესვლა შეწყვეტს მუშაობას, მისით ვხსნით იმ საიტის ერთ გვერდს, დღეში მაქსიმუმ ერთხელ, და ვინახავთ მხოლოდ იმას, ჯერ კიდევ მოქმედებდა თუ არა შესვლა და როდის იწურება. ჩვენ არასოდეს შევდივართ თქვენ ნაცვლად.",
	},
	"sq": {
		Pictures:  "Pas çdo veprimi që kryen një taf në një sajt, ruhet një pamje e faqes, kurrë e një faqeje pagese dhe kurrë kur është plotësuar një fushë karte, fjalëkalimi ose kodi.",
		Downloads: "Skedarët që taf-i shkarkon atje ruhen.",
		Kept:      "Ruhen të enkriptuara për atë lidhje, nuk i dërgohen kurrë ofruesit tonë të AI, dhe vetëm personat që menaxhojnë tafs-et e llogarisë suaj mund t'i hapin, nga Regjistri i taf-it. Fshihen pas 30 ditësh ose më herët, kur e shkëputni lidhjen.",
		Health:    "Për t'ju paralajmëruar para se një hyrje e ruajtur të pushojë së funksionuari, hapim me të një faqe të atij sajti, më së shumti një herë në ditë, dhe ruajmë vetëm nëse hyrja ishte ende e vlefshme dhe kur skadon. Nuk hyjmë kurrë në vendin tuaj.",
	},
	"sr": {
		Pictures:  "Posle svake radnje koju taf obavi na sajtu čuva se slika stranice, nikada stranice na kojoj se plaća i nikada dok je popunjeno polje kartice, lozinke ili koda.",
		Downloads: "Čuvaju se datoteke koje taf tamo preuzme.",
		Kept:      "Čuvaju se šifrovane za tu vezu, nikada se ne šalju našem dobavljaču veštačke inteligencije, a otvoriti ih mogu samo osobe koje upravljaju tafovima vašeg naloga, u Zapisniku tafa. Brišu se posle 30 dana ili ranije, kada prekinete vezu.",
		Health:    "Da bismo vas upozorili pre nego što sačuvana prijava prestane da radi, njome otvaramo jednu stranicu tog sajta, najviše jednom dnevno, i čuvamo samo da li je prijava još važila i kada ističe. Nikada se ne prijavljujemo umesto vas.",
	},
	"ar": {
		Pictures:  "بعد كل إجراء يقوم به الـ taf على موقع، تُحفظ صورة للصفحة، ولا تُحفظ أبدًا لصفحة دفع، ولا أثناء ملء حقل بطاقة أو كلمة مرور أو رمز.",
		Downloads: "تُحفظ الملفات التي ينزّلها الـ taf هناك.",
		Kept:      "تُحفظ مشفّرة لهذا الاتصال، ولا تُرسل أبدًا إلى مزوّد الذكاء الاصطناعي لدينا، ولا يمكن أن يفتحها إلا من يدير tafs حسابك، من سجل الـ taf. وتُحذف بعد 30 يومًا، أو قبل ذلك عندما تقطع الاتصال.",
		Health:    "لتنبيهك قبل أن يتوقف تسجيل دخول محفوظ عن العمل، نفتح به صفحة واحدة من ذلك الموقع، مرة واحدة في اليوم على الأكثر، ولا نحتفظ إلا بما إذا كان تسجيل الدخول لا يزال صالحًا ومتى ينتهي. لا نسجّل الدخول نيابةً عنك أبدًا.",
	},
	"zh": {
		Pictures:  "taf 在網站上每完成一個動作，就會保存一張該頁面的圖片；付款頁面絕不保存，卡片、密碼或驗證碼欄位已填寫時也絕不保存。",
		Downloads: "taf 在那裡下載的檔案會被保存。",
		Kept:      "這些內容只為該連線加密保存，絕不會傳給我們的 AI 供應商，而且只有管理您帳戶 taf 的人能從 taf 的紀錄中開啟。它們會在 30 天後刪除，若您提早中斷連線則會更早刪除。",
		Health:    "為了在已儲存的登入失效前提醒您，我們每天最多一次用它開啟該網站的一個頁面，只保存您是否仍在登入狀態以及該登入何時到期。我們絕不會替您登入。",
	},
	"th": {
		Pictures:  "หลังทุกการกระทำที่ taf ทำบนเว็บไซต์ จะมีการเก็บภาพของหน้านั้นไว้ แต่จะไม่เก็บภาพหน้าที่ชำระเงิน และจะไม่เก็บขณะที่ช่องบัตร รหัสผ่าน หรือรหัสมีข้อมูลกรอกอยู่",
		Downloads: "ไฟล์ที่ taf ดาวน์โหลดที่นั่นจะถูกเก็บไว้",
		Kept:      "สิ่งเหล่านี้ถูกเก็บแบบเข้ารหัสสำหรับการเชื่อมต่อนั้น ไม่เคยส่งไปยังผู้ให้บริการ AI ของเรา และมีเพียงผู้ที่จัดการ taf ของบัญชีคุณที่เปิดดูได้จากบันทึกของ taf สิ่งเหล่านี้จะถูกลบหลังจาก 30 วัน หรือเร็วกว่านั้นเมื่อคุณยกเลิกการเชื่อมต่อ",
		Health:    "เพื่อเตือนคุณก่อนที่การลงชื่อเข้าใช้ที่บันทึกไว้จะใช้ไม่ได้ เราจะใช้มันเปิดหน้าหนึ่งของเว็บไซต์นั้นไม่เกินวันละครั้ง และเก็บไว้เพียงว่าคุณยังลงชื่อเข้าใช้อยู่หรือไม่และการลงชื่อเข้าใช้นั้นจะหมดอายุเมื่อใด เราไม่เคยลงชื่อเข้าใช้แทนคุณ",
	},
	"vi": {
		Pictures:  "Sau mỗi thao tác taf thực hiện trên một trang, một hình ảnh của trang được lưu lại, không bao giờ là trang thanh toán, và không bao giờ khi một trường thẻ, mật khẩu hoặc mã đang được điền.",
		Downloads: "Các tệp taf tải xuống ở đó được lưu lại.",
		Kept:      "Chúng được lưu ở dạng mã hóa cho kết nối đó, không bao giờ được gửi đến nhà cung cấp AI của chúng tôi, và chỉ những người quản lý các taf của tài khoản bạn mới mở được, từ Sổ ghi của taf. Chúng bị xóa sau 30 ngày, hoặc sớm hơn khi bạn ngắt kết nối.",
		Health:    "Để cảnh báo bạn trước khi một lần đăng nhập đã lưu ngừng hoạt động, chúng tôi dùng nó mở một trang của trang web đó, tối đa một lần mỗi ngày, và chỉ lưu việc bạn còn đăng nhập hay không và khi nào lần đăng nhập đó hết hạn. Chúng tôi không bao giờ đăng nhập thay bạn.",
	},
	"id": {
		Pictures:  "Setelah setiap tindakan yang dilakukan taf di sebuah situs, gambar halaman itu disimpan, tetapi tidak pernah untuk halaman pembayaran, dan tidak pernah saat kolom kartu, kata sandi, atau kode sedang terisi.",
		Downloads: "File yang diunduh taf di sana disimpan.",
		Kept:      "Semuanya disimpan terenkripsi untuk koneksi tersebut, tidak pernah dikirim ke penyedia AI kami, dan hanya orang yang mengelola taf di akun Anda yang bisa membukanya, dari Catatan taf. Semuanya dihapus setelah 30 hari, atau lebih cepat saat Anda memutuskan koneksi.",
		Health:    "Untuk memperingatkan Anda sebelum login tersimpan berhenti berfungsi, kami membuka satu halaman situs itu dengannya, paling banyak sekali sehari, dan hanya menyimpan apakah login itu masih aktif dan kapan berakhirnya. Kami tidak pernah login atas nama Anda.",
	},
	"tr": {
		Pictures:  "Bir taf'ın bir sitede yaptığı her işlemden sonra sayfanın bir görüntüsü saklanır; ödeme yapılan bir sayfanın asla saklanmaz, bir kart, parola veya kod alanı doluyken de asla saklanmaz.",
		Downloads: "Taf'ın orada indirdiği dosyalar saklanır.",
		Kept:      "Bunlar o bağlantı için şifrelenmiş olarak saklanır, yapay zekâ sağlayıcımıza asla gönderilmez ve bunları yalnızca hesabınızın taf'larını yöneten kişiler taf'ın Kayıt ekranından açabilir. 30 gün sonra veya bağlantıyı daha önce keserseniz o anda silinir.",
		Health:    "Kayıtlı bir oturum açma bilgisi çalışmayı bırakmadan önce sizi uyarmak için onunla o sitenin tek bir sayfasını en fazla günde bir kez açarız ve yalnızca oturumun hâlâ açık olup olmadığını ve ne zaman sona erdiğini saklarız. Sizin yerinize asla oturum açmayız.",
	},
}

// withBrowserSwitches is text with its no-screenshot sentence swapped for
// what the switched-on features say. With every switch off, it's text as is.
func withBrowserSwitches(text, lang string, sw browserSwitches) string {
	on := hostedBrowserOn[lang]
	if sw.Pay {
		text = strings.Replace(text, hostedBrowserCantPay[lang], on.Pay, 1)
	}
	if !sw.Pictures && !sw.Downloads && !sw.Health {
		return text
	}
	var parts []string
	if sw.Pictures {
		parts = append(parts, on.Pictures)
	} else {
		parts = append(parts, hostedBrowserNoScreenshot[lang])
	}
	if sw.Downloads {
		parts = append(parts, on.Downloads)
	}
	if sw.Pictures || sw.Downloads {
		parts = append(parts, on.Kept)
	}
	if sw.Health {
		parts = append(parts, on.Health)
	}
	return strings.Replace(text, hostedBrowserNoScreenshot[lang], strings.Join(parts, " "), 1)
}

var hostedBrowserText = map[string]hostedBrowserItem{
	"en":    {"Our browser:", "when a taf works on a site without your own Chrome, it can use a browser KIFF runs for you in Amazon Web Services in the European Union (Ireland), only on the sites its connection lists. Each connection has its own session, closed when the taf's step is done. When a site needs you to sign in, you do it yourself, in a live view of that browser in the app. What you type passes through planque, tafs's connection service, to the browser, and is never stored or logged. The site's cookies are then kept encrypted for that connection only, and deleted when you disconnect it. The taf reads those pages as text and form fields, with the values of password, card and code fields removed, and any card number shown only by its last four digits. It can't type into those fields, and it can't pay or place an order. That text goes to our AI provider as part of the run, and is kept like any tool's result. For each change a taf makes, the result also carries the page before and after, as text masked the same way. No screenshot of these pages is kept. These pages can show other people's details, such as your customers'; KIFF processes them for you, as processor."},
	"de":    {"Unser Browser:", "Wenn ein taf auf einer Website ohne dein eigenes Chrome arbeitet, kann er einen Browser nutzen, den KIFF für dich bei Amazon Web Services in der Europäischen Union (Irland) betreibt, nur auf den Websites, die seine Verbindung aufführt. Jede Verbindung hat ihre eigene Sitzung, die endet, sobald der Schritt des tafs erledigt ist. Wenn eine Website eine Anmeldung braucht, meldest du dich selbst an, in einer Live-Ansicht dieses Browsers in der App. Was du eingibst, geht über planque, den Verbindungsdienst von tafs, an den Browser und wird nie gespeichert oder protokolliert. Die Cookies der Website werden dann verschlüsselt nur für diese Verbindung aufbewahrt und gelöscht, wenn du sie trennst. Der taf liest diese Seiten als Text und Formularfelder, ohne die Werte von Passwort-, Karten- und Codefeldern, und Kartennummern nur mit ihren letzten vier Ziffern. Er kann in diese Felder nichts eingeben, und er kann weder bezahlen noch eine Bestellung aufgeben. Dieser Text geht im Rahmen des Laufs an unseren KI-Anbieter und wird wie das Ergebnis jedes Werkzeugs aufbewahrt. Für jede Änderung, die ein taf vornimmt, enthält das Ergebnis auch die Seite davor und danach, als Text, auf dieselbe Weise maskiert. Von diesen Seiten wird kein Screenshot aufbewahrt. Diese Seiten können Angaben anderer Personen zeigen, etwa deiner Kunden; KIFF verarbeitet sie für dich, als Auftragsverarbeiter."},
	"es":    {"Nuestro navegador:", "cuando un taf trabaja en un sitio sin tu propio Chrome, puede usar un navegador que KIFF ejecuta para ti en Amazon Web Services en la Unión Europea (Irlanda), solo en los sitios que indica su conexión. Cada conexión tiene su propia sesión, que se cierra cuando termina el paso del taf. Cuando un sitio necesita que inicies sesión, lo haces tú, en una vista en directo de ese navegador en la app. Lo que escribes pasa por planque, el servicio de conexiones de tafs, hasta el navegador, y nunca se guarda ni se registra. Las cookies del sitio se guardan después cifradas solo para esa conexión, y se eliminan cuando la desconectas. El taf lee esas páginas como texto y campos de formulario, sin los valores de los campos de contraseña, tarjeta y código, y con cualquier número de tarjeta reducido a sus cuatro últimas cifras. No puede escribir en esos campos, ni pagar ni hacer un pedido. Ese texto va a nuestro proveedor de IA como parte de la ejecución, y se guarda como el resultado de cualquier herramienta. Por cada cambio que hace un taf, el resultado lleva también la página de antes y la de después, como texto enmascarado del mismo modo. No se guarda ninguna captura de estas páginas. Estas páginas pueden mostrar datos de otras personas, como tus clientes; KIFF los trata por cuenta tuya, como encargado del tratamiento."},
	"fr":    {"Notre navigateur :", "quand un taf travaille sur un site sans votre propre Chrome, il peut utiliser un navigateur que KIFF exécute pour vous chez Amazon Web Services dans l'Union européenne (Irlande), uniquement sur les sites que sa connexion indique. Chaque connexion a sa propre session, fermée quand l'étape du taf est terminée. Quand un site vous demande de vous connecter, vous le faites vous-même, dans une vue en direct de ce navigateur dans l'app. Ce que vous tapez passe par planque, le service de connexion de tafs, jusqu'au navigateur, et n'est jamais conservé ni journalisé. Les cookies du site sont ensuite conservés chiffrés pour cette seule connexion, et supprimés quand vous la déconnectez. Le taf lit ces pages comme du texte et des champs de formulaire, sans les valeurs des champs de mot de passe, de carte et de code, et tout numéro de carte réduit à ses quatre derniers chiffres. Il ne peut rien saisir dans ces champs, ni payer, ni passer une commande. Ce texte va à notre fournisseur d'IA dans le cadre de l'exécution, et il est conservé comme le résultat de tout outil. Pour chaque modification que fait un taf, le résultat contient aussi la page avant et après, sous forme de texte masqué de la même façon. Aucune capture d'écran de ces pages n'est conservée. Ces pages peuvent montrer des informations sur d'autres personnes, comme vos clients ; KIFF les traite pour vous, en tant que sous-traitant."},
	"it":    {"Il nostro browser:", "quando un taf lavora su un sito senza il tuo Chrome, può usare un browser che KIFF gestisce per te su Amazon Web Services nell'Unione europea (Irlanda), solo sui siti indicati dalla sua connessione. Ogni connessione ha la sua sessione, chiusa quando il passaggio del taf è finito. Quando un sito ti chiede di accedere, lo fai tu, in una vista dal vivo di quel browser nell'app. Ciò che scrivi passa attraverso planque, il servizio di connessione di tafs, fino al browser, e non viene mai conservato né registrato. I cookie del sito vengono poi conservati cifrati solo per quella connessione, ed eliminati quando la scolleghi. Il taf legge quelle pagine come testo e campi di modulo, senza i valori dei campi di password, carta e codice, e con ogni numero di carta ridotto alle ultime quattro cifre. Non può scrivere in quei campi, né pagare né fare un ordine. Quel testo va al nostro fornitore di IA come parte dell'esecuzione, ed è conservato come il risultato di qualsiasi strumento. Per ogni modifica che un taf fa, il risultato contiene anche la pagina prima e dopo, come testo mascherato allo stesso modo. Non viene conservato alcuno screenshot di queste pagine. Queste pagine possono mostrare dati di altre persone, come i tuoi clienti; KIFF li tratta per conto tuo, come responsabile del trattamento."},
	"nl":    {"Onze browser:", "als een taf op een site werkt zonder je eigen Chrome, kan hij een browser gebruiken die KIFF voor je draait bij Amazon Web Services in de Europese Unie (Ierland), alleen op de sites die zijn koppeling noemt. Elke koppeling heeft een eigen sessie, die sluit zodra de stap van de taf klaar is. Als een site wil dat je inlogt, doe je dat zelf, in een live weergave van die browser in de app. Wat je typt gaat via planque, de koppelingsdienst van tafs, naar de browser, en wordt nooit opgeslagen of gelogd. De cookies van de site worden daarna versleuteld bewaard voor alleen die koppeling, en verwijderd als je die loskoppelt. De taf leest die pagina's als tekst en formuliervelden, zonder de waarden van wachtwoord-, kaart- en codevelden, en met elk kaartnummer alleen als de laatste vier cijfers. Hij kan niet in die velden typen, en niet betalen of een bestelling plaatsen. Die tekst gaat als deel van de uitvoering naar onze AI-aanbieder, en wordt bewaard zoals het resultaat van elk hulpmiddel. Voor elke wijziging die een taf doet, bevat het resultaat ook de pagina ervoor en erna, als tekst die op dezelfde manier is afgeschermd. Van deze pagina's wordt geen screenshot bewaard. Deze pagina's kunnen gegevens van anderen tonen, zoals die van je klanten; KIFF verwerkt ze voor jou, als verwerker."},
	"pl":    {"Nasza przeglądarka:", "gdy taf pracuje na stronie bez Twojego własnego Chrome, może użyć przeglądarki, którą KIFF uruchamia dla Ciebie w Amazon Web Services w Unii Europejskiej (Irlandia), tylko na stronach wymienionych w jego połączeniu. Każde połączenie ma własną sesję, zamykaną, gdy krok tafa się skończy. Gdy strona wymaga zalogowania, logujesz się sam, w podglądzie na żywo tej przeglądarki w aplikacji. To, co wpisujesz, trafia przez planque, usługę połączeń tafs, do przeglądarki i nigdy nie jest przechowywane ani zapisywane w logach. Pliki cookie strony są potem przechowywane zaszyfrowane tylko dla tego połączenia i usuwane, gdy je rozłączysz. Taf czyta te strony jako tekst i pola formularzy, bez wartości pól haseł, kart i kodów, a każdy numer karty widzi tylko jako cztery ostatnie cyfry. Nie może wpisywać niczego w te pola ani płacić, ani składać zamówień. Ten tekst trafia do naszego dostawcy AI w ramach uruchomienia i jest przechowywany jak wynik każdego narzędzia. Przy każdej zmianie, którą wprowadza taf, wynik zawiera też stronę przed i po, jako tekst zamaskowany w ten sam sposób. Żaden zrzut ekranu tych stron nie jest przechowywany. Te strony mogą pokazywać dane innych osób, na przykład Twoich klientów; KIFF przetwarza je w Twoim imieniu, jako podmiot przetwarzający."},
	"pt":    {"O nosso navegador:", "quando um taf trabalha num site sem o seu próprio Chrome, pode usar um navegador que a KIFF executa para si na Amazon Web Services, na União Europeia (Irlanda), apenas nos sites que a sua ligação indica. Cada ligação tem a sua própria sessão, fechada quando o passo do taf termina. Quando um site precisa que inicie sessão, é o próprio que o faz, numa vista em direto desse navegador na app. O que escreve passa pelo planque, o serviço de ligações do tafs, até ao navegador, e nunca é guardado nem registado. Os cookies do site ficam depois guardados, cifrados, só para essa ligação, e são apagados quando a desliga. O taf lê essas páginas como texto e campos de formulário, sem os valores dos campos de palavra-passe, cartão e código, e com qualquer número de cartão reduzido aos últimos quatro dígitos. Não pode escrever nesses campos, nem pagar, nem fazer uma encomenda. Esse texto vai para o nosso fornecedor de IA como parte da execução, e é guardado como o resultado de qualquer ferramenta. Por cada alteração que um taf faz, o resultado inclui também a página antes e depois, como texto ocultado da mesma forma. Nenhuma captura de ecrã destas páginas é guardada. Estas páginas podem mostrar dados de outras pessoas, como os seus clientes; a KIFF trata-os por sua conta, como subcontratante."},
	"pt-br": {"Nosso navegador:", "quando um taf trabalha em um site sem o seu próprio Chrome, ele pode usar um navegador que a KIFF executa para você na Amazon Web Services, na União Europeia (Irlanda), apenas nos sites que a conexão dele indica. Cada conexão tem a sua própria sessão, encerrada quando a etapa do taf termina. Quando um site pede login, você mesmo faz, em uma visualização ao vivo desse navegador no app. O que você digita passa pelo planque, o serviço de conexões do tafs, até o navegador, e nunca é armazenado nem registrado. Os cookies do site ficam depois guardados, criptografados, só para essa conexão, e são apagados quando você a desconecta. O taf lê essas páginas como texto e campos de formulário, sem os valores dos campos de senha, cartão e código, e com qualquer número de cartão reduzido aos quatro últimos dígitos. Ele não pode digitar nesses campos, nem pagar, nem fazer um pedido. Esse texto vai para o nosso provedor de IA como parte da execução e é guardado como o resultado de qualquer ferramenta. Para cada alteração que um taf faz, o resultado inclui também a página antes e depois, como texto mascarado da mesma forma. Nenhuma captura de tela dessas páginas é guardada. Essas páginas podem mostrar dados de outras pessoas, como os seus clientes; a KIFF os trata em seu nome, como operadora."},
	"ko":    {"KIFF의 브라우저:", "taf가 사용자의 Chrome 없이 사이트에서 작업할 때는, KIFF가 유럽연합(아일랜드)의 Amazon Web Services에서 사용자를 위해 실행하는 브라우저를 사용할 수 있으며, 연결에 적힌 사이트에서만 사용합니다. 각 연결에는 자체 세션이 있으며, taf의 단계가 끝나면 닫힙니다. 사이트에 로그인이 필요하면 앱 안의 해당 브라우저 실시간 화면에서 사용자가 직접 로그인합니다. 입력한 내용은 tafs의 연결 서비스인 planque를 거쳐 브라우저로 전달되며, 저장되거나 기록되지 않습니다. 그 후 사이트의 쿠키는 해당 연결에만 암호화되어 보관되고, 연결을 해제하면 삭제됩니다. taf는 이 페이지를 텍스트와 양식 필드로 읽으며, 비밀번호·카드·코드 필드의 값은 제거되고 카드 번호는 마지막 네 자리만 보입니다. 이 필드에 입력할 수 없으며, 결제하거나 주문할 수 없습니다. 이 텍스트는 실행의 일부로 AI 제공업체에 전달되며, 다른 도구의 결과처럼 보관됩니다. taf가 무언가를 변경할 때마다 결과에는 변경 전후의 페이지도 같은 방식으로 가린 텍스트로 포함됩니다. 이 페이지의 스크린샷은 보관하지 않습니다. 이 페이지에는 고객 등 다른 사람의 정보가 보일 수 있으며, KIFF는 처리자로서 사용자를 대신해 이를 처리합니다."},
	"ja":    {"KIFFのブラウザ：", "tafがあなた自身のChromeを使わずにサイトで作業するときは、KIFFが欧州連合（アイルランド）のAmazon Web Servicesであなたのために動かすブラウザを使えます。使えるのは、その接続に記載されたサイトだけです。接続ごとに専用のセッションがあり、tafのステップが終わると閉じます。サイトでサインインが必要なときは、アプリ内のそのブラウザのライブ表示で、あなた自身がサインインします。入力した内容はtafsの接続サービスであるplanqueを通ってブラウザに届き、保存も記録もされません。その後、サイトのCookieはその接続専用に暗号化して保管され、接続を解除すると削除されます。tafはこれらのページをテキストとフォーム項目として読みます。パスワード、カード、コードの項目の値は取り除かれ、カード番号は下4桁だけが示されます。これらの項目に入力することはできず、支払いも注文もできません。このテキストは実行の一部としてAIプロバイダーに送られ、他のツールの結果と同じように保管されます。tafが何かを変更するたびに、結果には変更前後のページも、同じように伏せたテキストとして含まれます。これらのページのスクリーンショットは保管しません。これらのページには、顧客など他の人の情報が表示されることがあります。KIFFは処理者として、あなたに代わってそれを処理します。"},
	"et":    {"Meie brauser:", "Kui taf töötab saidil ilma teie enda Chrome'ita, võib ta kasutada brauserit, mida KIFF käitab teie jaoks Amazon Web Servicesis Euroopa Liidus (Iirimaal), ainult saitidel, mis on tema ühenduses loetletud. Igal ühendusel on oma seanss, mis suletakse, kui tafi samm on tehtud. Kui sait vajab sisselogimist, logite ise sisse, selle brauseri otsevaates rakenduses. See, mida sisestate, läheb tafsi ühendusteenuse planque kaudu brauserisse ega salvestata ega logita kunagi. Saidi küpsiseid hoitakse seejärel krüpteeritult ainult selle ühenduse jaoks ja need kustutatakse, kui ühenduse katkestate. Taf loeb neid lehti tekstina ja vormiväljadena, ilma parooli-, kaardi- ja koodiväljade väärtusteta ning iga kaardinumber näidatakse ainult viimase nelja numbriga. Ta ei saa nendesse väljadesse kirjutada ega maksta ega tellimust esitada. See tekst läheb käivituse osana meie tehisintellekti teenusepakkujale ja seda hoitakse nagu mis tahes tööriista tulemust. Iga muudatuse puhul, mille taf teeb, sisaldab tulemus ka lehte enne ja pärast, samamoodi maskeeritud tekstina. Nendest lehtedest ühtegi kuvatõmmist ei säilitata. Need lehed võivad näidata teiste inimeste andmeid, näiteks teie klientide omi; KIFF töötleb neid teie eest volitatud töötlejana."},
	"lv":    {"Mūsu pārlūks:", "Kad taf strādā vietnē bez jūsu paša Chrome, tas var izmantot pārlūku, ko KIFF darbina jūsu vietā Amazon Web Services Eiropas Savienībā (Īrijā), tikai vietnēs, kas norādītas tā savienojumā. Katram savienojumam ir sava sesija, kas tiek aizvērta, kad taf darbība ir pabeigta. Ja vietnē jāpierakstās, jūs to darāt paši, šī pārlūka tiešraides skatā lietotnē. Tas, ko ierakstāt, caur planque, tafs savienojumu pakalpojumu, nonāk pārlūkā un nekad netiek glabāts vai reģistrēts žurnālos. Pēc tam vietnes sīkdatnes tiek glabātas šifrētas tikai šim savienojumam un tiek dzēstas, kad to atvienojat. Taf lasa šīs lapas kā tekstu un veidlapu laukus bez paroļu, karšu un kodu lauku vērtībām, un katrs kartes numurs redzams tikai ar pēdējiem četriem cipariem. Tas nevar rakstīt šajos laukos, nevar maksāt un nevar veikt pasūtījumu. Šis teksts darbības ietvaros nonāk pie mūsu MI pakalpojuma sniedzēja un tiek glabāts kā jebkura rīka rezultāts. Par katru taf veikto izmaiņu rezultātā ir arī lapa pirms un pēc tās, kā tādā pašā veidā maskēts teksts. Netiek glabāts neviens šo lapu ekrānuzņēmums. Šajās lapās var būt redzami citu cilvēku dati, piemēram, jūsu klientu; KIFF tos apstrādā jūsu vārdā kā apstrādātājs."},
	"el":    {"Το πρόγραμμα περιήγησής μας:", "Όταν ένα taf εργάζεται σε έναν ιστότοπο χωρίς το δικό σας Chrome, μπορεί να χρησιμοποιήσει ένα πρόγραμμα περιήγησης που εκτελεί η KIFF για εσάς στην Amazon Web Services στην Ευρωπαϊκή Ένωση (Ιρλανδία), μόνο στους ιστότοπους που αναφέρει η σύνδεσή του. Κάθε σύνδεση έχει τη δική της συνεδρία, που κλείνει όταν ολοκληρωθεί το βήμα του taf. Όταν ένας ιστότοπος χρειάζεται να συνδεθείτε, το κάνετε εσείς, σε μια ζωντανή προβολή αυτού του προγράμματος περιήγησης μέσα στην εφαρμογή. Ό,τι πληκτρολογείτε περνά από το planque, την υπηρεσία συνδέσεων του tafs, στο πρόγραμμα περιήγησης, και δεν αποθηκεύεται ούτε καταγράφεται ποτέ. Τα cookies του ιστότοπου φυλάσσονται στη συνέχεια κρυπτογραφημένα μόνο για αυτή τη σύνδεση, και διαγράφονται όταν την αποσυνδέσετε. Το taf διαβάζει αυτές τις σελίδες ως κείμενο και πεδία φόρμας, χωρίς τις τιμές των πεδίων κωδικού πρόσβασης, κάρτας και κωδικού, και με κάθε αριθμό κάρτας μόνο με τα τέσσερα τελευταία ψηφία. Δεν μπορεί να πληκτρολογήσει σε αυτά τα πεδία, ούτε να πληρώσει ή να κάνει παραγγελία. Αυτό το κείμενο πηγαίνει στον πάροχο τεχνητής νοημοσύνης μας ως μέρος της εκτέλεσης, και φυλάσσεται όπως το αποτέλεσμα κάθε εργαλείου. Για κάθε αλλαγή που κάνει ένα taf, το αποτέλεσμα περιέχει επίσης τη σελίδα πριν και μετά, ως κείμενο κρυμμένο με τον ίδιο τρόπο. Δεν φυλάσσεται κανένα στιγμιότυπο οθόνης αυτών των σελίδων. Αυτές οι σελίδες μπορεί να δείχνουν στοιχεία άλλων ανθρώπων, όπως των πελατών σας· η KIFF τα επεξεργάζεται για λογαριασμό σας, ως εκτελούσα την επεξεργασία."},
	"lt":    {"Mūsų naršyklė:", "Kai taf dirba svetainėje be jūsų pačių Chrome, jis gali naudoti naršyklę, kurią KIFF jums paleidžia Amazon Web Services Europos Sąjungoje (Airijoje), tik svetainėse, kurios nurodytos jo ryšyje. Kiekvienas ryšys turi savo seansą, kuris uždaromas, kai taf žingsnis baigtas. Kai svetainėje reikia prisijungti, prisijungiate patys, tiesioginiame tos naršyklės vaizde programėlėje. Tai, ką įvedate, per planque, tafs ryšių paslaugą, patenka į naršyklę ir niekada nesaugoma ir neįrašoma į žurnalus. Tada svetainės slapukai saugomi užšifruoti tik tam ryšiui ir ištrinami, kai jį atjungiate. Taf skaito tuos puslapius kaip tekstą ir formos laukus, be slaptažodžių, kortelių ir kodų laukų reikšmių, o kiekvienas kortelės numeris rodomas tik paskutiniais keturiais skaitmenimis. Jis negali rašyti į tuos laukus, negali mokėti ir negali pateikti užsakymo. Tas tekstas vykdymo metu siunčiamas mūsų DI paslaugų teikėjui ir saugomas kaip bet kurio įrankio rezultatas. Kiekvienam taf atliktam pakeitimui rezultate yra ir puslapis prieš ir po jo, kaip tokiu pat būdu užmaskuotas tekstas. Jokia šių puslapių ekrano kopija nesaugoma. Šiuose puslapiuose gali būti matyti kitų žmonių duomenys, pavyzdžiui, jūsų klientų; KIFF juos tvarko jūsų vardu kaip duomenų tvarkytojas."},
	"cs":    {"Náš prohlížeč:", "Když taf pracuje na webu bez vašeho vlastního Chromu, může použít prohlížeč, který pro vás KIFF provozuje v Amazon Web Services v Evropské unii (Irsko), jen na webech, které uvádí jeho připojení. Každé připojení má vlastní relaci, která se zavře, když je krok tafu hotový. Když web potřebuje, abyste se přihlásili, uděláte to sami, v živém náhledu tohoto prohlížeče v aplikaci. Co napíšete, jde přes planque, službu připojení aplikace tafs, do prohlížeče a nikdy se neukládá ani nezapisuje do protokolů. Soubory cookie webu se pak uchovávají šifrované jen pro toto připojení a smažou se, když ho odpojíte. Taf čte tyto stránky jako text a pole formulářů, bez hodnot polí pro hesla, karty a kódy a s každým číslem karty zobrazeným jen posledními čtyřmi číslicemi. Do těchto polí nemůže psát, nemůže platit ani zadat objednávku. Tento text jde v rámci běhu našemu poskytovateli AI a uchovává se jako výsledek kteréhokoli nástroje. U každé změny, kterou taf provede, obsahuje výsledek také stránku před ní a po ní, jako text skrytý stejným způsobem. Žádný snímek obrazovky těchto stránek se neuchovává. Tyto stránky mohou ukazovat údaje jiných lidí, například vašich zákazníků; KIFF je zpracovává za vás jako zpracovatel."},
	"sk":    {"Náš prehliadač:", "Keď taf pracuje na webe bez vášho vlastného Chromu, môže použiť prehliadač, ktorý pre vás KIFF prevádzkuje v Amazon Web Services v Európskej únii (Írsko), len na weboch, ktoré uvádza jeho pripojenie. Každé pripojenie má vlastnú reláciu, ktorá sa zatvorí, keď je krok tafu hotový. Keď web potrebuje, aby ste sa prihlásili, urobíte to sami, v živom náhľade tohto prehliadača v aplikácii. To, čo napíšete, ide cez planque, službu pripojení tafs, do prehliadača a nikdy sa neukladá ani nezapisuje do denníkov. Súbory cookie webu sa potom uchovávajú šifrované len pre toto pripojenie a vymažú sa, keď ho odpojíte. Taf číta tieto stránky ako text a polia formulárov, bez hodnôt polí pre heslá, karty a kódy a s každým číslom karty zobrazeným len poslednými štyrmi číslicami. Do týchto polí nemôže písať, nemôže platiť ani zadať objednávku. Tento text ide v rámci behu nášmu poskytovateľovi AI a uchováva sa ako výsledok ktoréhokoľvek nástroja. Pri každej zmene, ktorú taf urobí, obsahuje výsledok aj stránku pred ňou a po nej, ako text skrytý rovnakým spôsobom. Žiadna snímka obrazovky týchto stránok sa neuchováva. Tieto stránky môžu ukazovať údaje iných ľudí, napríklad vašich zákazníkov; KIFF ich spracúva za vás ako sprostredkovateľ."},
	"sl":    {"Naš brskalnik:", "Ko taf dela na spletnem mestu brez vašega lastnega Chroma, lahko uporabi brskalnik, ki ga KIFF za vas poganja v Amazon Web Services v Evropski uniji (Irska), samo na spletnih mestih, ki jih navaja njegova povezava. Vsaka povezava ima svojo sejo, ki se zapre, ko je korak tafa končan. Ko spletno mesto zahteva prijavo, se prijavite sami, v živem pogledu tega brskalnika v aplikaciji. Kar vtipkate, gre prek planque, storitve povezav aplikacije tafs, v brskalnik in se nikoli ne shrani ali zapiše v dnevnike. Piškotki spletnega mesta se nato hranijo šifrirani samo za to povezavo in se izbrišejo, ko jo prekinete. Taf bere te strani kot besedilo in polja obrazcev, brez vrednosti polj za gesla, kartice in kode, vsaka številka kartice pa je prikazana samo z zadnjimi štirimi števkami. V ta polja ne more pisati, ne more plačati in ne more oddati naročila. To besedilo gre v okviru izvajanja našemu ponudniku UI in se hrani kot rezultat katerega koli orodja. Pri vsaki spremembi, ki jo naredi taf, rezultat vsebuje tudi stran pred njo in po njej, kot besedilo, skrito na enak način. Nobenega posnetka zaslona teh strani ne hranimo. Na teh straneh so lahko vidni podatki drugih ljudi, na primer vaših strank; KIFF jih obdeluje za vas kot obdelovalec."},
	"hu":    {"A mi böngészőnk:", "Amikor egy taf a saját Chrome-ja nélkül dolgozik egy webhelyen, használhat egy böngészőt, amelyet a KIFF az Ön számára futtat az Amazon Web Servicesnél az Európai Unióban (Írország), csak a kapcsolatában felsorolt webhelyeken. Minden kapcsolatnak saját munkamenete van, amely a taf lépésének végén bezárul. Ha egy webhely bejelentkezést kér, azt Ön maga végzi el, a böngésző élő nézetében az alkalmazásban. Amit begépel, a planque-on, a tafs kapcsolati szolgáltatásán keresztül jut a böngészőhöz, és soha nem tároljuk és nem naplózzuk. A webhely sütijeit ezután titkosítva, csak ehhez a kapcsolathoz őrizzük, és töröljük, amikor a kapcsolatot bontja. A taf ezeket az oldalakat szövegként és űrlapmezőkként olvassa, a jelszó-, kártya- és kódmezők értékei nélkül, a kártyaszámokat pedig csak az utolsó négy számjegyükkel. Ezekbe a mezőkbe nem írhat, nem fizethet, és nem adhat le rendelést. Ez a szöveg a futás részeként az MI-szolgáltatónkhoz kerül, és úgy őrizzük, mint bármely eszköz eredményét. Minden módosításnál, amelyet egy taf végez, az eredmény a módosítás előtti és utáni oldalt is tartalmazza, ugyanígy elfedett szövegként. Ezekről az oldalakról nem őrzünk képernyőképet. Ezeken az oldalakon mások adatai is látszhatnak, például az Ön ügyfeleié; a KIFF ezeket az Ön nevében, adatfeldolgozóként kezeli."},
	"ro":    {"Browserul nostru:", "Când un taf lucrează pe un site fără propriul dumneavoastră Chrome, poate folosi un browser pe care KIFF îl rulează pentru dumneavoastră în Amazon Web Services, în Uniunea Europeană (Irlanda), doar pe site-urile pe care le indică conexiunea sa. Fiecare conexiune are propria sesiune, închisă când pasul taf-ului s-a încheiat. Când un site vă cere să vă autentificați, o faceți dumneavoastră, într-o vizualizare live a acelui browser în aplicație. Ce tastați trece prin planque, serviciul de conexiuni al tafs, până la browser și nu este niciodată stocat sau înregistrat. Cookie-urile site-ului sunt apoi păstrate criptate doar pentru acea conexiune și șterse când o deconectați. Taf-ul citește acele pagini ca text și câmpuri de formular, fără valorile câmpurilor de parolă, card și cod, iar orice număr de card apare doar cu ultimele patru cifre. Nu poate scrie în acele câmpuri, nu poate plăti și nu poate plasa o comandă. Acel text ajunge la furnizorul nostru de IA ca parte a rulării și este păstrat ca rezultatul oricărui instrument. Pentru fiecare modificare pe care o face un taf, rezultatul conține și pagina dinainte și de după, ca text mascat la fel. Nu se păstrează nicio captură de ecran a acestor pagini. Aceste pagini pot arăta datele altor persoane, de exemplu ale clienților dumneavoastră; KIFF le prelucrează în numele dumneavoastră, ca persoană împuternicită."},
	"bg":    {"Нашият браузър:", "Когато taf работи в сайт без вашия собствен Chrome, той може да използва браузър, който KIFF изпълнява за вас в Amazon Web Services в Европейския съюз (Ирландия), само в сайтовете, посочени в неговата връзка. Всяка връзка има своя сесия, която се затваря, когато стъпката на taf приключи. Когато сайт изисква вход, вие влизате сами, в изглед на живо на този браузър в приложението. Това, което въвеждате, минава през planque, услугата за връзки на tafs, до браузъра и никога не се съхранява и не се записва в журнали. След това бисквитките на сайта се пазят шифровани само за тази връзка и се изтриват, когато я прекъснете. Taf чете тези страници като текст и полета на формуляри, без стойностите на полетата за пароли, карти и кодове, а всеки номер на карта се вижда само с последните четири цифри. Той не може да въвежда в тези полета, нито да плаща, нито да прави поръчка. Този текст отива при нашия доставчик на ИИ като част от изпълнението и се пази като резултата на всеки инструмент. За всяка промяна, която taf прави, резултатът съдържа и страницата преди и след нея, като текст, скрит по същия начин. Не се пази никаква екранна снимка на тези страници. Тези страници може да показват данни на други хора, например на вашите клиенти; KIFF ги обработва от ваше име, като обработващ лични данни."},
	"hr":    {"Naš preglednik:", "Kad taf radi na web-mjestu bez vašeg vlastitog Chromea, može koristiti preglednik koji KIFF za vas pokreće u Amazon Web Servicesu u Europskoj uniji (Irska), samo na web-mjestima koja navodi njegova veza. Svaka veza ima vlastitu sesiju, koja se zatvara kad je korak tafa gotov. Kad web-mjesto traži prijavu, prijavljujete se sami, u prikazu uživo tog preglednika u aplikaciji. Ono što upišete ide preko planquea, usluge veza aplikacije tafs, do preglednika i nikad se ne pohranjuje niti bilježi u zapisnike. Kolačići web-mjesta zatim se čuvaju šifrirani samo za tu vezu i brišu se kad je prekinete. Taf čita te stranice kao tekst i polja obrazaca, bez vrijednosti polja za lozinke, kartice i kodove, a svaki broj kartice vidi se samo po zadnje četiri znamenke. Ne može upisivati u ta polja, ne može plaćati ni naručivati. Taj tekst ide našem pružatelju umjetne inteligencije kao dio izvođenja i čuva se kao rezultat bilo kojeg alata. Za svaku promjenu koju taf napravi, rezultat sadrži i stranicu prije i poslije, kao tekst skriven na isti način. Ne čuva se nijedna snimka zaslona tih stranica. Te stranice mogu prikazivati podatke drugih ljudi, na primjer vaših kupaca; KIFF ih obrađuje u vaše ime, kao izvršitelj obrade."},
	"dz":    {"ང་བཅས་ཀྱི་བརྡ་འཚོལ་འབད་མི།", "taf གིས་ ཁྱེད་རའི་ Chrome མེད་པར་ ཡིག་ཐོག་ཅིག་ནང་ ལཱ་འབད་བའི་སྐབས་ KIFF གིས་ ཁྱེད་ཀྱི་དོན་ལུ་ ཡུ་རོབ་མཐུན་ཚོགས་ (Ireland) ནང་གི་ Amazon Web Services ནང་ གཡོག་བཀོལ་མི་ བརྡ་འཚོལ་འབད་མི་ཅིག་ ལག་ལེན་འཐབ་ཚུགས། འདི་ཡང་ མཐུད་ལམ་ནང་ཐོ་བཀོད་ཡོད་པའི་ ཡིག་ཐོག་ཚུ་ནང་རྐྱངམ་ཅིག་ཨིན། མཐུད་ལམ་རེ་རེ་ལུ་ རང་སོའི་ལཱ་ཡུན་ཡོདཔ་དང་ taf གི་རིམ་པ་ཚར་བའི་སྐབས་ ཁ་བསྡམ་འོང་། ཡིག་ཐོག་ཅིག་གིས་ ནང་འཛུལ་དགོཔ་ཨིན་པ་ཅིན་ ཁྱེད་རང་གིས་ གློག་རིམ་ནང་གི་ བརྡ་འཚོལ་འབད་མི་དེའི་ ཐད་ཀར་མཐོང་སྣང་ནང་ ནང་འཛུལ་འབད་དགོ། ཁྱེད་ཀྱིས་ཡིག་དཔར་བརྐྱབ་མི་དེ་ tafs གི་མཐུད་ལམ་ཞབས་ཏོག་ planque བརྒྱུད་དེ་ བརྡ་འཚོལ་འབད་མི་ལུ་འགྱོཝ་ཨིན་ནི་དང་ ནམ་ཡང་ བསྐྱབ་ཞིནམ་ཡང་ ཐོ་བཀོད་ཡང་ མི་འབད། དེ་ལས་ ཡིག་ཐོག་གི་ cookies ཚུ་ མཐུད་ལམ་དེ་ཁོ་ན་གི་དོན་ལུ་ གསང་བཟོ་འབད་དེ་བཞགཔ་ཨིན་ནི་དང་ ཁྱེད་ཀྱིས་མཐུད་ལམ་བཏོན་པའི་སྐབས་ བཏོན་གཏང་འོང་། taf གིས་ ཤོག་ལེབ་དེ་ཚུ་ ཡིག་འབྲུ་དང་ འགོད་ཤོག་གི་ས་སྒོ་སྦེ་ ལྷག་ནི་ཨིན། གསང་ཚིག་ ཤོག་བྱང་ ཨང་རྟགས་ཀྱི་ས་སྒོའི་ གནས་གོང་ཚུ་ བཏོན་ཡོདཔ་དང་ ཤོག་བྱང་ཨང་ག་ཅི་ཡང་ མཐའ་མའི་ཨང་ཡིག་བཞི་རྐྱངམ་ཅིག་ སྟོནམ་ཨིན། ས་སྒོ་དེ་ཚུ་ནང་ ཡིག་དཔར་རྐྱབ་མི་ཚུགས་ དངུལ་སྤྲོད་ནི་དང་ བཀའ་རྒྱ་བཙུགས་ནི་ཡང་ མི་ཚུགས། ཡིག་འབྲུ་དེ་ ལཱ་གི་ཆ་ཤས་སྦེ་ ང་བཅས་ཀྱི་ AI བྱིན་མི་ལུ་འགྱོཝ་ཨིན་ནི་དང་ ལག་ཆས་ག་ཅི་གི་གྲུབ་འབྲས་བཟུམ་སྦེ་ བཞགཔ་ཨིན། taf གིས་ བསྒྱུར་བཅོས་རེ་རེ་འབད་བའི་སྐབས་ གྲུབ་འབྲས་ནང་ བསྒྱུར་བཅོས་ཀྱི་ཧེ་མ་དང་ཤུལ་མའི་ ཤོག་ལེབ་ཡང་ ཐབས་ལམ་གཅིག་པ་སྦེ་ སྦ་ཡོད་པའི་ ཡིག་འབྲུ་སྦེ་ཡོདཔ་ཨིན། ཤོག་ལེབ་འདི་ཚུ་གི་ གསལ་གཞི་པར་ཅི་ཡང་ མི་བཞག ཤོག་ལེབ་འདི་ཚུ་ནང་ ཁྱེད་ཀྱི་ཚོང་མགྲོན་བཟུམ་ མི་གཞན་གྱི་ གནས་སྡུད་སྟོན་འོང་། KIFF གིས་ ལག་ལེན་པ་སྦེ་ ཁྱེད་ཀྱི་དོན་ལུ་ ལག་ལེན་འཐབ་ཨིན།"},
	"dv":    {"އަޅުގަނޑުމެންގެ ބްރައުޒަރު:", "taf އެއް ތިޔަބައިމީހާގެ އަމިއްލަ Chrome ނެތި ސައިޓެއްގައި މަސައްކަތްކުރާއިރު، ޔޫރަޕިއަން ޔޫނިއަނުގެ (އަޔަލޭންޑް) Amazon Web Services ގައި KIFF އިން ތިޔަބައިމީހާއަށްޓަކައި ހިންގާ ބްރައުޒަރެއް ބޭނުންކުރެވިދާނެ، ހަމައެކަނި އޭގެ ކަނެކްޝަނުގައި ބުނާ ސައިޓްތަކުގައި. ކޮންމެ ކަނެކްޝަނަކަށް ވަކި ސެޝަނެއް ހުންނާނެ، އަދި taf ގެ ފިޔަވަޅު ނިމުމުން އެ ސެޝަން ބަންދުކުރެވޭނެ. ސައިޓަކަށް ލޮގިން ކުރަން ޖެހިއްޖެނަމަ، އެޕްގައި އެ ބްރައުޒަރުގެ ލައިވް ވިއުއެއްގައި ތިޔަބައިމީހާ އަމިއްލައަށް ލޮގިން ކުރައްވާނީ. ތިޔަބައިމީހާ ޖަހާ އެއްޗެއް tafs ގެ ކަނެކްޝަން ޚިދުމަތް planque ގެ ތެރެއިން ބްރައުޒަރަށް ދެއެވެ، އަދި އެއްވެސް ވަގުތެއްގައި ރައްކާވެސް ނުކުރެވޭ، ލޮގްވެސް ނުކުރެވޭ. ދެން ސައިޓުގެ ކުކީސް އެ ކަނެކްޝަނަށް އެކަނި އެންކްރިޕްޓްކޮށް ރައްކާކުރެވޭނެ، އަދި ކަނެކްޝަން ކަނޑާލުމުން ފޮހެލެވޭނެ. taf އިން އެ ޕޭޖްތައް ކިޔާނީ ލިޔުމާއި ފޯމް ފީލްޑްތަކެއްގެ ގޮތުގައި، ޕާސްވޯޑާއި ކާޑާއި ކޯޑު ފީލްޑްތަކުގެ އަގުތައް ނަގާފައި، އަދި ކޮންމެ ކާޑު ނަންބަރެއް ފެންނާނީ ފަހު ހަތަރު އަކުރު އެކަނި. އެ ފީލްޑްތަކުގައި އޭނާއަށް ލިޔެވޭކަށް ނެތް، ފައިސާ ދައްކައެއް، އޯޑަރެއް ކުރެވޭކަށްވެސް ނެތް. އެ ލިޔުން ރަންގެ ބައެއްގެ ގޮތުގައި އަޅުގަނޑުމެންގެ AI ފޯރުކޮށްދޭ ފަރާތަށް ދެއެވެ، އަދި އެހެން ކޮންމެ ޓޫލެއްގެ ނަތީޖާއެއް ފަދައިން ރައްކާކުރެވޭ. taf އިން ކުރާ ކޮންމެ ބަދަލަކަށް، ނަތީޖާގައި ބަދަލުގެ ކުރިންނާއި ފަހުގެ ޕޭޖްވެސް ހިމެނޭ، ހަމަ އެގޮތަށް ފޮރުވާފައިވާ ލިޔުމެއްގެ ގޮތުގައި. މި ޕޭޖްތަކުގެ އެއްވެސް ސްކްރީންޝޮޓެއް ރައްކާ ނުކުރެވޭ. މި ޕޭޖްތަކުގައި ތިޔަބައިމީހާގެ ކަސްޓަމަރުން ފަދަ އެހެން މީހުންގެ މަޢުލޫމާތު ފެނިދާނެ؛ KIFF އިން އެ މަޢުލޫމާތު ޕްރޮސެސްކުރަނީ ތިޔަބައިމީހާގެ ފަރާތުން، ޕްރޮސެސަރެއްގެ ގޮތުގައި."},
	"tg":    {"Браузери мо:", "вақте ки taf дар сомона бе Chrome-и худи шумо кор мекунад, метавонад браузереро истифода барад, ки KIFF барои шумо дар Amazon Web Services дар Иттиҳоди Аврупо (Ирландия) кор мефармояд, танҳо дар сомонаҳое, ки пайвасти он номбар мекунад. Ҳар пайваст сеанси худро дорад, ки вақте қадами taf анҷом ёфт, баста мешавад. Вақте сомона воридшавиро талаб мекунад, шумо худатон ворид мешавед, дар намоиши зиндаи ҳамон браузер дар барнома. Он чи шумо менависед, тавассути planque, хизмати пайвастҳои tafs, ба браузер мерасад ва ҳеҷ гоҳ нигоҳ дошта ё сабт карда намешавад. Сипас кукиҳои сомона рамзгузорӣшуда танҳо барои ҳамон пайваст нигоҳ дошта мешаванд ва вақте шумо онро қатъ мекунед, нест карда мешаванд. Taf ин саҳифаҳоро ҳамчун матн ва майдонҳои шакл мехонад, бе арзишҳои майдонҳои парол, корт ва код, ва ҳар рақами корт танҳо бо чор рақами охираш нишон дода мешавад. Он ба ин майдонҳо навишта наметавонад, пардохт карда наметавонад ва фармоиш дода наметавонад. Ин матн ҳамчун қисми иҷро ба провайдери AI-и мо меравад ва мисли натиҷаи ҳар асбоб нигоҳ дошта мешавад. Барои ҳар тағйире, ки taf мекунад, натиҷа инчунин саҳифаро пеш ва пас аз он дар бар мегирад, ҳамчун матне, ки ҳамин тавр пинҳон карда шудааст. Ягон акси экрани ин саҳифаҳо нигоҳ дошта намешавад. Ин саҳифаҳо метавонанд маълумоти одамони дигар, масалан, мизоҷони шуморо нишон диҳанд; KIFF онҳоро аз номи шумо ҳамчун коркардкунанда коркард мекунад."},
	"tk":    {"Biziň brauzerimiz:", "taf siziň öz Chrome-yňyz bolmazdan bir sahypada işlände, KIFF-iň siziň üçin Ýewropa Bileleşiginde (Irlandiýa) Amazon Web Services-de işledýän brauzerini ulanyp biler, diňe onuň baglanyşygynda görkezilen sahypalarda. Her baglanyşygyň öz sessiýasy bar, ol taf-yň ädimi tamamlananda ýapylýar. Sahypa girmegi talap edende, siz programmadaky şol brauzeriň göni görnüşinde özüňiz girýärsiňiz. Ýazanyňyz tafs-yň baglanyşyk hyzmaty bolan planque arkaly brauzere geçýär we hiç haçan saklanmaýar ýa-da ýazga alynmaýar. Soňra sahypanyň cookie-leri diňe şol baglanyşyk üçin şifrlenip saklanýar we siz ony aýyranyňyzda pozulýar. Taf bu sahypalary tekst we forma meýdançalary hökmünde okaýar, parol, kart we kod meýdançalarynyň bahalary aýrylýar, islendik kart belgisi diňe soňky dört sanynda görkezilýär. Ol bu meýdançalara ýazyp, töläp ýa-da sargyt edip bilmeýär. Bu tekst işleýşiň bir bölegi hökmünde AI üpjün edijimize gidýär we islendik guralyň netijesi ýaly saklanýar. Taf-yň eden her üýtgetmesi üçin netijede üýtgetmeden öňki we soňky sahypa hem şol bir görnüşde gizlenen tekst hökmünde bar. Bu sahypalaryň hiç bir ekran suraty saklanmaýar. Bu sahypalarda başga adamlaryň, meselem, müşderileriňiziň maglumatlary görünip biler; KIFF olary siziň adyňyzdan işleýji hökmünde işleýär."},
	"ur":    {"ہمارا براؤزر:", "جب کوئی taf آپ کے اپنے Chrome کے بغیر کسی سائٹ پر کام کرتا ہے، تو وہ ایک ایسا براؤزر استعمال کر سکتا ہے جو KIFF آپ کے لیے یورپی یونین (آئرلینڈ) میں Amazon Web Services پر چلاتا ہے، صرف اُن سائٹس پر جو اس کے کنکشن میں درج ہیں۔ ہر کنکشن کا اپنا سیشن ہوتا ہے، جو taf کا قدم مکمل ہونے پر بند ہو جاتا ہے۔ جب کسی سائٹ پر سائن اِن کرنا ہو، تو آپ خود کرتے ہیں، ایپ میں اس براؤزر کے لائیو منظر میں۔ آپ جو لکھتے ہیں وہ tafs کی کنکشن سروس planque سے ہو کر براؤزر تک جاتا ہے، اور کبھی محفوظ یا لاگ نہیں کیا جاتا۔ پھر سائٹ کی کوکیز صرف اسی کنکشن کے لیے انکرپٹ کر کے رکھی جاتی ہیں، اور کنکشن منقطع کرنے پر حذف ہو جاتی ہیں۔ taf ان صفحات کو متن اور فارم کے خانوں کے طور پر پڑھتا ہے، پاس ورڈ، کارڈ اور کوڈ کے خانوں کی قدریں ہٹا کر، اور ہر کارڈ نمبر صرف آخری چار ہندسوں کے ساتھ دکھا کر۔ وہ ان خانوں میں نہیں لکھ سکتا، نہ ادائیگی کر سکتا ہے اور نہ آرڈر دے سکتا ہے۔ یہ متن رَن کے حصے کے طور پر ہمارے AI فراہم کنندہ کو جاتا ہے، اور کسی بھی ٹول کے نتیجے کی طرح رکھا جاتا ہے۔ taf کی ہر تبدیلی کے لیے نتیجے میں تبدیلی سے پہلے اور بعد کا صفحہ بھی ہوتا ہے، اسی طرح چھپائے گئے متن کے طور پر۔ ان صفحات کا کوئی اسکرین شاٹ نہیں رکھا جاتا۔ ان صفحات پر دوسرے لوگوں کی معلومات نظر آ سکتی ہیں، جیسے آپ کے گاہکوں کی؛ KIFF انہیں آپ کی طرف سے، پروسیسر کے طور پر، پروسیس کرتا ہے۔"},
	"hi":    {"हमारा ब्राउज़र:", "जब कोई taf आपके अपने Chrome के बिना किसी साइट पर काम करता है, तो वह एक ऐसा ब्राउज़र इस्तेमाल कर सकता है जिसे KIFF आपके लिए यूरोपीय संघ (आयरलैंड) में Amazon Web Services पर चलाता है, सिर्फ़ उन साइटों पर जो उसके कनेक्शन में दी गई हैं। हर कनेक्शन का अपना सेशन होता है, जो taf का चरण पूरा होने पर बंद हो जाता है। जब किसी साइट पर साइन-इन करना हो, तो आप ख़ुद करते हैं, ऐप में उस ब्राउज़र के लाइव व्यू में। आप जो लिखते हैं वह tafs की कनेक्शन सेवा planque से होकर ब्राउज़र तक जाता है, और कभी सहेजा या लॉग नहीं किया जाता। फिर साइट की कुकीज़ सिर्फ़ उसी कनेक्शन के लिए एन्क्रिप्ट करके रखी जाती हैं, और कनेक्शन हटाने पर मिटा दी जाती हैं। taf उन पेजों को टेक्स्ट और फ़ॉर्म फ़ील्ड के रूप में पढ़ता है, पासवर्ड, कार्ड और कोड फ़ील्ड के मान हटाकर, और हर कार्ड नंबर सिर्फ़ उसके आख़िरी चार अंकों से दिखाकर। वह उन फ़ील्ड में नहीं लिख सकता, न भुगतान कर सकता है, न ऑर्डर दे सकता है। यह टेक्स्ट रन के हिस्से के रूप में हमारे AI प्रदाता को जाता है, और किसी भी टूल के नतीजे की तरह रखा जाता है। taf के हर बदलाव के लिए नतीजे में बदलाव से पहले और बाद का पेज भी होता है, उसी तरह छिपाए गए टेक्स्ट के रूप में। इन पेजों का कोई स्क्रीनशॉट नहीं रखा जाता। इन पेजों पर दूसरे लोगों की जानकारी दिख सकती है, जैसे आपके ग्राहकों की; KIFF इसे आपकी ओर से, प्रोसेसर के रूप में, प्रोसेस करता है।"},
	"ta":    {"எங்கள் உலாவி:", "ஒரு taf உங்கள் சொந்த Chrome இல்லாமல் ஒரு தளத்தில் வேலை செய்யும்போது, ஐரோப்பிய ஒன்றியத்தில் (அயர்லாந்து) Amazon Web Services இல் KIFF உங்களுக்காக இயக்கும் ஓர் உலாவியைப் பயன்படுத்தலாம், அதன் இணைப்பில் பட்டியலிடப்பட்ட தளங்களில் மட்டும். ஒவ்வோர் இணைப்புக்கும் அதன் சொந்த அமர்வு உண்டு, taf இன் படி முடிந்ததும் அது மூடப்படும். ஒரு தளத்தில் உள்நுழைய வேண்டியிருந்தால், ஆப்பில் உள்ள அந்த உலாவியின் நேரலைக் காட்சியில் நீங்களே உள்நுழைவீர்கள். நீங்கள் தட்டச்சு செய்வது tafs இன் இணைப்புச் சேவையான planque வழியாக உலாவிக்குச் செல்கிறது, ஒருபோதும் சேமிக்கப்படுவதோ பதிவு செய்யப்படுவதோ இல்லை. பின்னர் தளத்தின் குக்கீகள் அந்த இணைப்புக்காக மட்டும் மறையாக்கம் செய்து வைக்கப்படும், இணைப்பைத் துண்டிக்கும்போது நீக்கப்படும். taf அந்தப் பக்கங்களை உரையாகவும் படிவப் புலங்களாகவும் படிக்கிறது, கடவுச்சொல், அட்டை, குறியீட்டுப் புலங்களின் மதிப்புகள் நீக்கப்பட்டு, எந்த அட்டை எண்ணும் கடைசி நான்கு இலக்கங்களால் மட்டும் காட்டப்படும். அந்தப் புலங்களில் அது தட்டச்சு செய்ய முடியாது, பணம் செலுத்தவோ ஆர்டர் செய்யவோ முடியாது. அந்த உரை இயக்கத்தின் ஒரு பகுதியாக எங்கள் AI வழங்குநருக்குச் செல்கிறது, எந்தக் கருவியின் முடிவையும் போலவே வைக்கப்படுகிறது. taf செய்யும் ஒவ்வொரு மாற்றத்துக்கும், முடிவில் மாற்றத்துக்கு முன்னும் பின்னும் உள்ள பக்கமும் அதே வழியில் மறைக்கப்பட்ட உரையாக இருக்கும். இந்தப் பக்கங்களின் எந்தத் திரைப்பிடிப்பும் வைக்கப்படுவதில்லை. இந்தப் பக்கங்களில் உங்கள் வாடிக்கையாளர்கள் போன்ற பிறரின் விவரங்கள் தெரியலாம்; KIFF அவற்றை உங்களுக்காக, செயலாக்குநராகச் செயலாக்குகிறது."},
	"si":    {"අපගේ බ්‍රවුසරය:", "taf එකක් ඔබේම Chrome නැතිව වෙබ් අඩවියක වැඩ කරන විට, යුරෝපා සංගමයේ (අයර්ලන්තය) Amazon Web Services හි KIFF ඔබ වෙනුවෙන් ධාවනය කරන බ්‍රවුසරයක් භාවිත කළ හැකිය, එහි සම්බන්ධතාවයේ ලැයිස්තුගත අඩවිවල පමණි. සෑම සම්බන්ධතාවයකටම තමන්ගේම සැසියක් ඇත, taf එකේ පියවර අවසන් වූ විට එය වැසේ. අඩවියකට පිවිසීමට අවශ්‍ය වූ විට, යෙදුමේ එම බ්‍රවුසරයේ සජීවී දසුනක ඔබම පිවිසෙයි. ඔබ ටයිප් කරන දේ tafs හි සම්බන්ධතා සේවාව වන planque හරහා බ්‍රවුසරයට යයි, එය කිසිදා ගබඩා කිරීම හෝ ලොග් කිරීම සිදු නොවේ. ඉන්පසු අඩවියේ cookies එම සම්බන්ධතාවය සඳහා පමණක් සංකේතනය කර තබා ගන්නා අතර, ඔබ එය විසන්ධි කළ විට මකා දමයි. taf එම පිටු පෙළ සහ පෝරම ක්ෂේත්‍ර ලෙස කියවයි, මුරපද, කාඩ්පත් සහ කේත ක්ෂේත්‍රවල අගයන් ඉවත් කර, ඕනෑම කාඩ්පත් අංකයක් අවසාන ඉලක්කම් හතරෙන් පමණක් පෙන්වමින්. එයට එම ක්ෂේත්‍රවල ටයිප් කිරීමට, ගෙවීමට හෝ ඇණවුමක් කිරීමට නොහැක. එම පෙළ ධාවනයේ කොටසක් ලෙස අපගේ AI සපයන්නා වෙත යන අතර, ඕනෑම මෙවලමක ප්‍රතිඵලයක් මෙන් තබා ගනී. taf එකක් කරන සෑම වෙනසකටම, ප්‍රතිඵලයේ වෙනසට පෙර සහ පසු පිටුවද එලෙසම සඟවන ලද පෙළක් ලෙස ඇත. මෙම පිටුවල කිසිදු තිර රුවක් තබා නොගනී. මෙම පිටුවල ඔබේ පාරිභෝගිකයන් වැනි අන් අයගේ විස්තර පෙනිය හැක; KIFF ඒවා ඔබ වෙනුවෙන්, සකසන්නෙකු ලෙස සකසයි."},
	"lo":    {"ໂປຣແກຣມທ່ອງເວັບຂອງພວກເຮົາ:", "ເມື່ອ taf ເຮັດວຽກຢູ່ເວັບໄຊໃດໜຶ່ງໂດຍບໍ່ມີ Chrome ຂອງທ່ານເອງ, ມັນສາມາດໃຊ້ໂປຣແກຣມທ່ອງເວັບທີ່ KIFF ແລ່ນໃຫ້ທ່ານຢູ່ Amazon Web Services ໃນສະຫະພາບເອີຣົບ (ໄອແລນ), ສະເພາະເວັບໄຊທີ່ການເຊື່ອມຕໍ່ຂອງມັນລະບຸໄວ້ເທົ່ານັ້ນ. ແຕ່ລະການເຊື່ອມຕໍ່ມີເຊດຊັນຂອງຕົນເອງ, ເຊິ່ງຈະປິດເມື່ອຂັ້ນຕອນຂອງ taf ສຳເລັດ. ເມື່ອເວັບໄຊຕ້ອງການໃຫ້ທ່ານເຂົ້າສູ່ລະບົບ, ທ່ານເຮັດເອງ ໃນມຸມມອງສົດຂອງໂປຣແກຣມທ່ອງເວັບນັ້ນໃນແອັບ. ສິ່ງທີ່ທ່ານພິມຈະຜ່ານ planque, ບໍລິການເຊື່ອມຕໍ່ຂອງ tafs, ໄປຫາໂປຣແກຣມທ່ອງເວັບ, ແລະ ບໍ່ເຄີຍຖືກເກັບ ຫຼື ບັນທຶກໄວ້. ຈາກນັ້ນ cookies ຂອງເວັບໄຊຈະຖືກເກັບແບບເຂົ້າລະຫັດສະເພາະການເຊື່ອມຕໍ່ນັ້ນ, ແລະ ຖືກລຶບເມື່ອທ່ານຕັດການເຊື່ອມຕໍ່. taf ອ່ານໜ້າເຫຼົ່ານັ້ນເປັນຂໍ້ຄວາມ ແລະ ຊ່ອງແບບຟອມ, ໂດຍເອົາຄ່າຂອງຊ່ອງລະຫັດຜ່ານ, ບັດ ແລະ ລະຫັດອອກ, ແລະ ເລກບັດໃດກໍຕາມຈະສະແດງພຽງສີ່ຕົວສຸດທ້າຍ. ມັນບໍ່ສາມາດພິມໃສ່ຊ່ອງເຫຼົ່ານັ້ນ, ບໍ່ສາມາດຈ່າຍເງິນ ຫຼື ສັ່ງຊື້ໄດ້. ຂໍ້ຄວາມນັ້ນສົ່ງໄປຫາຜູ້ໃຫ້ບໍລິການ AI ຂອງພວກເຮົາເປັນສ່ວນໜຶ່ງຂອງການແລ່ນ, ແລະ ຖືກເກັບໄວ້ຄືກັບຜົນຂອງເຄື່ອງມືໃດກໍຕາມ. ສຳລັບທຸກການປ່ຽນແປງທີ່ taf ເຮັດ, ຜົນຍັງມີໜ້າກ່ອນ ແລະ ຫຼັງ, ເປັນຂໍ້ຄວາມທີ່ຖືກປິດບັງແບບດຽວກັນ. ບໍ່ມີການເກັບພາບໜ້າຈໍຂອງໜ້າເຫຼົ່ານີ້. ໜ້າເຫຼົ່ານີ້ອາດສະແດງຂໍ້ມູນຂອງຄົນອື່ນ ເຊັ່ນ ລູກຄ້າຂອງທ່ານ; KIFF ປະມວນຜົນຂໍ້ມູນເຫຼົ່ານັ້ນແທນທ່ານ, ໃນຖານະຜູ້ປະມວນຜົນ."},
	"km":    {"កម្មវិធីរុករករបស់យើង៖", "នៅពេល taf ធ្វើការលើគេហទំព័រមួយដោយគ្មាន Chrome ផ្ទាល់របស់អ្នក វាអាចប្រើកម្មវិធីរុករកមួយដែល KIFF ដំណើរការសម្រាប់អ្នកនៅលើ Amazon Web Services ក្នុងសហភាពអឺរ៉ុប (អៀរឡង់) តែលើគេហទំព័រដែលការតភ្ជាប់របស់វារាយបញ្ជីប៉ុណ្ណោះ។ ការតភ្ជាប់នីមួយៗមានវគ្គផ្ទាល់ខ្លួន ដែលបិទនៅពេលជំហានរបស់ taf ចប់។ នៅពេលគេហទំព័រត្រូវការឱ្យអ្នកចូល អ្នកចូលដោយខ្លួនឯង ក្នុងទិដ្ឋភាពផ្សាយផ្ទាល់នៃកម្មវិធីរុករកនោះក្នុងកម្មវិធី។ អ្វីដែលអ្នកវាយឆ្លងកាត់ planque ដែលជាសេវាតភ្ជាប់របស់ tafs ទៅកាន់កម្មវិធីរុករក ហើយមិនដែលត្រូវបានរក្សាទុក ឬកត់ត្រាទេ។ បន្ទាប់មក cookies របស់គេហទំព័រត្រូវបានរក្សាទុកដោយអ៊ិនគ្រីបសម្រាប់តែការតភ្ជាប់នោះ ហើយត្រូវបានលុបនៅពេលអ្នកផ្ដាច់វា។ taf អានទំព័រទាំងនោះជាអត្ថបទ និងវាលទម្រង់ ដោយដកតម្លៃនៃវាលពាក្យសម្ងាត់ កាត និងកូដចេញ ហើយលេខកាតណាមួយបង្ហាញតែលេខបួនខ្ទង់ចុងក្រោយ។ វាមិនអាចវាយក្នុងវាលទាំងនោះ មិនអាចបង់ប្រាក់ ឬដាក់ការបញ្ជាទិញបានទេ។ អត្ថបទនោះទៅកាន់អ្នកផ្ដល់ AI របស់យើងជាផ្នែកនៃដំណើរការ ហើយត្រូវបានរក្សាទុកដូចលទ្ធផលនៃឧបករណ៍ណាមួយ។ សម្រាប់ការផ្លាស់ប្ដូរនីមួយៗដែល taf ធ្វើ លទ្ធផលក៏មានទំព័រមុន និងក្រោយ ជាអត្ថបទដែលបិទបាំងតាមរបៀបដូចគ្នា។ គ្មានរូបថតអេក្រង់នៃទំព័រទាំងនេះត្រូវបានរក្សាទុកទេ។ ទំព័រទាំងនេះអាចបង្ហាញព័ត៌មានរបស់អ្នកដទៃ ដូចជាអតិថិជនរបស់អ្នក; KIFF ដំណើរការវាជំនួសអ្នក ក្នុងនាមជាអ្នកដំណើរការ។"},
	"ne":    {"हाम्रो ब्राउजर:", "जब कुनै taf ले तपाईंको आफ्नै Chrome बिना कुनै साइटमा काम गर्छ, उसले KIFF ले तपाईंका लागि युरोपेली संघ (आयरल्याण्ड) मा Amazon Web Services मा चलाउने ब्राउजर प्रयोग गर्न सक्छ, उसको जडानमा सूचीबद्ध साइटहरूमा मात्र। हरेक जडानको आफ्नै सत्र हुन्छ, जुन taf को चरण सकिएपछि बन्द हुन्छ। कुनै साइटमा साइन इन गर्नुपर्दा, एपमा त्यो ब्राउजरको लाइभ दृश्यमा तपाईं आफैँ गर्नुहुन्छ। तपाईंले टाइप गरेको कुरा tafs को जडान सेवा planque हुँदै ब्राउजरसम्म जान्छ, र कहिल्यै भण्डारण वा लग गरिँदैन। त्यसपछि साइटका कुकीहरू त्यो जडानका लागि मात्र इन्क्रिप्ट गरेर राखिन्छन्, र जडान हटाउँदा मेटाइन्छन्। taf ले ती पृष्ठहरू पाठ र फारम फिल्डका रूपमा पढ्छ, पासवर्ड, कार्ड र कोड फिल्डका मानहरू हटाएर, र कुनै पनि कार्ड नम्बर अन्तिम चार अङ्कले मात्र देखाएर। ऊ ती फिल्डमा टाइप गर्न, भुक्तानी गर्न वा अर्डर दिन सक्दैन। त्यो पाठ रनको भागका रूपमा हाम्रो AI प्रदायकलाई जान्छ, र कुनै पनि उपकरणको नतिजाजस्तै राखिन्छ। taf ले गर्ने हरेक परिवर्तनका लागि, नतिजामा परिवर्तनअघि र पछिको पृष्ठ पनि उसरी नै लुकाइएको पाठका रूपमा हुन्छ। यी पृष्ठहरूको कुनै स्क्रिनसट राखिँदैन। यी पृष्ठहरूमा तपाईंका ग्राहकजस्ता अरू मानिसहरूको विवरण देखिन सक्छ; KIFF ले तिनलाई तपाईंको तर्फबाट, प्रशोधकका रूपमा प्रशोधन गर्छ।"},
	"mn":    {"Манай хөтөч:", "taf таны өөрийн Chrome-гүйгээр сайт дээр ажиллахдаа KIFF-ийн танд зориулан Европын холбоонд (Ирланд) Amazon Web Services дээр ажиллуулдаг хөтчийг ашиглаж болно, зөвхөн холболтод нь заасан сайтууд дээр. Холболт бүр өөрийн гэсэн сешнтэй бөгөөд taf-ийн алхам дуусахад хаагдана. Сайт нэвтрэхийг шаардвал та аппын доторх тэр хөтчийн шууд харагдацад өөрөө нэвтэрнэ. Таны бичсэн зүйл tafs-ийн холболтын үйлчилгээ planque-аар дамжин хөтөч рүү очих бөгөөд хэзээ ч хадгалагдахгүй, бүртгэгдэхгүй. Дараа нь сайтын cookie-нууд зөвхөн тэр холболтод зориулан шифрлэгдэж хадгалагдах ба та холболтыг салгахад устгагдана. Taf эдгээр хуудсыг текст болон маягтын талбар болгон уншина, нууц үг, карт, кодын талбаруудын утгыг хасч, ямар ч картын дугаарыг зөвхөн сүүлийн дөрвөн оронгоор харуулна. Тэр эдгээр талбарт бичих, төлбөр хийх, захиалга өгөх боломжгүй. Тэр текст ажиллуулалтын нэг хэсэг болж манай AI нийлүүлэгч рүү очих ба ямар ч хэрэгслийн үр дүнгийн адил хадгалагдана. Taf-ийн хийсэн өөрчлөлт бүрийн хувьд үр дүнд өөрчлөлтийн өмнөх ба дараах хуудас мөн адил аргаар нуусан текст хэлбэрээр багтана. Эдгээр хуудасны ямар ч дэлгэцийн зураг хадгалагдахгүй. Эдгээр хуудсанд таны үйлчлүүлэгчид зэрэг бусад хүмүүсийн мэдээлэл харагдаж болно; KIFF тэдгээрийг таны өмнөөс, боловсруулагчийн хувиар боловсруулна."},
	"mk":    {"Нашиот прелистувач:", "кога taf работи на страница без вашиот сопствен Chrome, може да користи прелистувач што KIFF го извршува за вас во Amazon Web Services во Европската Унија (Ирска), само на страниците што ги наведува неговата врска. Секоја врска има своја сесија, која се затвора кога чекорот на taf ќе заврши. Кога страница бара најава, се најавувате сами, во приказ во живо на тој прелистувач во апликацијата. Она што го пишувате оди преку planque, услугата за врски на tafs, до прелистувачот и никогаш не се зачувува ниту се запишува во дневници. Колачињата на страницата потоа се чуваат шифрирани само за таа врска и се бришат кога ќе ја прекинете. Taf ги чита тие страници како текст и полиња од формулари, без вредностите на полињата за лозинки, картички и кодови, а секој број на картичка се гледа само по последните четири цифри. Не може да пишува во тие полиња, ниту да плаќа, ниту да прави нарачка. Тој текст оди кај нашиот давател на ВИ како дел од извршувањето и се чува како резултатот на секоја алатка. За секоја промена што ја прави taf, резултатот ја содржи и страницата пред и по неа, како текст скриен на ист начин. Не се чува ниту една слика од екранот на овие страници. Овие страници може да покажуваат податоци на други луѓе, на пример на вашите клиенти; KIFF ги обработува во ваше име, како обработувач."},
	"ca":    {"El nostre navegador:", "quan un taf treballa en un lloc sense el vostre propi Chrome, pot fer servir un navegador que KIFF executa per a vosaltres a Amazon Web Services a la Unió Europea (Irlanda), només als llocs que indica la seva connexió. Cada connexió té la seva pròpia sessió, que es tanca quan acaba el pas del taf. Quan un lloc necessita que hi inicieu la sessió, ho feu vosaltres mateixos, en una vista en directe d'aquest navegador a l'app. El que escriviu passa per planque, el servei de connexions de tafs, fins al navegador, i mai no es desa ni es registra. Després, les galetes del lloc es desen xifrades només per a aquesta connexió, i s'eliminen quan la desconnecteu. El taf llegeix aquestes pàgines com a text i camps de formulari, sense els valors dels camps de contrasenya, targeta i codi, i amb qualsevol número de targeta reduït a les quatre últimes xifres. No pot escriure en aquests camps, ni pagar ni fer una comanda. Aquest text va al nostre proveïdor d'IA com a part de l'execució, i es desa com el resultat de qualsevol eina. Per cada canvi que fa un taf, el resultat porta també la pàgina d'abans i la de després, com a text emmascarat de la mateixa manera. No es desa cap captura d'aquestes pàgines. Aquestes pàgines poden mostrar dades d'altres persones, com els vostres clients; KIFF les tracta per compte vostre, com a encarregat del tractament."},
	"he":    {"הדפדפן שלנו:", "כש-taf עובד באתר בלי ה-Chrome שלכם, הוא יכול להשתמש בדפדפן ש-KIFF מפעילה עבורכם ב-Amazon Web Services באיחוד האירופי (אירלנד), רק באתרים שהחיבור שלו מפרט. לכל חיבור יש סשן משלו, שנסגר כשהשלב של ה-taf מסתיים. כשאתר דורש התחברות, אתם מתחברים בעצמכם, בתצוגה חיה של הדפדפן הזה באפליקציה. מה שאתם מקלידים עובר דרך planque, שירות החיבורים של tafs, אל הדפדפן, ולעולם אינו נשמר או נרשם ביומן. לאחר מכן קובצי ה-cookie של האתר נשמרים מוצפנים לחיבור הזה בלבד, ונמחקים כשאתם מנתקים אותו. ה-taf קורא את הדפים האלה כטקסט ושדות טופס, בלי הערכים של שדות סיסמה, כרטיס וקוד, וכל מספר כרטיס מוצג רק בארבע הספרות האחרונות. הוא לא יכול להקליד בשדות האלה, וגם לא לשלם או לבצע הזמנה. הטקסט הזה עובר לספק ה-AI שלנו כחלק מההרצה, ונשמר כמו התוצאה של כל כלי. לכל שינוי שה-taf עושה, התוצאה כוללת גם את הדף לפני ואחרי, כטקסט שהוסתר באותו אופן. לא נשמר שום צילום מסך של הדפים האלה. הדפים האלה עשויים להציג פרטים של אנשים אחרים, כמו הלקוחות שלכם; KIFF מעבדת אותם עבורכם, כמעבד."},
	"bn":    {"আমাদের ব্রাউজার:", "কোনো taf যখন আপনার নিজের Chrome ছাড়া কোনো সাইটে কাজ করে, তখন সে এমন একটি ব্রাউজার ব্যবহার করতে পারে যা KIFF আপনার জন্য ইউরোপীয় ইউনিয়নে (আয়ারল্যান্ড) Amazon Web Services-এ চালায়, শুধু তার সংযোগে তালিকাভুক্ত সাইটগুলোতে। প্রতিটি সংযোগের নিজস্ব সেশন থাকে, যা taf-এর ধাপ শেষ হলে বন্ধ হয়। কোনো সাইটে সাইন ইন করতে হলে, অ্যাপে সেই ব্রাউজারের লাইভ ভিউতে আপনি নিজেই করেন। আপনি যা টাইপ করেন তা tafs-এর সংযোগ পরিষেবা planque হয়ে ব্রাউজারে যায়, এবং কখনো সংরক্ষণ বা লগ করা হয় না। তারপর সাইটের কুকিগুলো শুধু সেই সংযোগের জন্য এনক্রিপ্ট করে রাখা হয়, এবং সংযোগ বিচ্ছিন্ন করলে মুছে ফেলা হয়। taf সেই পৃষ্ঠাগুলো টেক্সট ও ফর্মের ঘর হিসেবে পড়ে, পাসওয়ার্ড, কার্ড ও কোডের ঘরের মান সরিয়ে, এবং যেকোনো কার্ড নম্বর শুধু শেষ চার অঙ্কে দেখিয়ে। সে ওই ঘরগুলোতে টাইপ করতে, অর্থ পরিশোধ করতে বা অর্ডার দিতে পারে না। সেই টেক্সট রানের অংশ হিসেবে আমাদের AI প্রদানকারীর কাছে যায়, এবং যেকোনো টুলের ফলাফলের মতো রাখা হয়। taf-এর প্রতিটি পরিবর্তনের জন্য ফলাফলে পরিবর্তনের আগের ও পরের পৃষ্ঠাও থাকে, একইভাবে লুকানো টেক্সট হিসেবে। এই পৃষ্ঠাগুলোর কোনো স্ক্রিনশট রাখা হয় না। এই পৃষ্ঠাগুলোতে আপনার গ্রাহকদের মতো অন্যদের তথ্য দেখা যেতে পারে; KIFF আপনার পক্ষ থেকে, প্রসেসর হিসেবে, সেগুলো প্রক্রিয়া করে।"},
	"az":    {"Bizim brauzerimiz:", "taf sizin öz Chrome-unuz olmadan bir saytda işləyəndə, KIFF-in sizin üçün Avropa İttifaqında (İrlandiya) Amazon Web Services-də işlətdiyi brauzerdən istifadə edə bilər, yalnız bağlantısında göstərilən saytlarda. Hər bağlantının öz sessiyası var, taf-ın addımı bitəndə bağlanır. Sayt daxil olmağı tələb edəndə, tətbiqdə həmin brauzerin canlı görünüşündə özünüz daxil olursunuz. Yazdığınız şey tafs-ın bağlantı xidməti olan planque vasitəsilə brauzerə keçir və heç vaxt saxlanmır və ya qeydə alınmır. Sonra saytın kukiləri yalnız həmin bağlantı üçün şifrələnmiş şəkildə saxlanır və bağlantını kəsəndə silinir. Taf bu səhifələri mətn və forma sahələri kimi oxuyur, parol, kart və kod sahələrinin dəyərləri silinmiş halda, istənilən kart nömrəsi isə yalnız son dörd rəqəmi ilə göstərilir. O, bu sahələrə yaza, ödəniş edə və ya sifariş verə bilməz. Bu mətn işləmənin bir hissəsi kimi AI təchizatçımıza gedir və istənilən alətin nəticəsi kimi saxlanır. Taf-ın etdiyi hər dəyişiklik üçün nəticədə dəyişiklikdən əvvəlki və sonrakı səhifə də eyni şəkildə gizlədilmiş mətn kimi olur. Bu səhifələrin heç bir ekran görüntüsü saxlanmır. Bu səhifələrdə müştəriləriniz kimi başqa insanların məlumatları görünə bilər; KIFF onları sizin adınızdan, emalçı kimi emal edir."},
	"hy":    {"Մեր դիտարկիչը՝", "երբ taf-ն աշխատում է կայքում առանց ձեր սեփական Chrome-ի, այն կարող է օգտագործել դիտարկիչ, որը KIFF-ն աշխատեցնում է ձեզ համար Amazon Web Services-ում Եվրոպական միությունում (Իռլանդիա), միայն այն կայքերում, որոնք նշված են նրա կապում։ Յուրաքանչյուր կապ ունի իր սեսիան, որը փակվում է, երբ taf-ի քայլն ավարտվում է։ Երբ կայքը մուտք է պահանջում, դուք ինքներդ եք մուտք գործում՝ հավելվածում այդ դիտարկիչի ուղիղ տեսքում։ Այն, ինչ մուտքագրում եք, planque-ի՝ tafs-ի կապերի ծառայության միջոցով հասնում է դիտարկիչին և երբեք չի պահվում կամ գրանցվում։ Այնուհետև կայքի cookie-ները պահվում են գաղտնագրված միայն այդ կապի համար և ջնջվում են, երբ անջատում եք այն։ taf-ն այդ էջերը կարդում է որպես տեքստ և ձևի դաշտեր՝ առանց գաղտնաբառի, քարտի և կոդի դաշտերի արժեքների, իսկ ցանկացած քարտի համար ցույց է տրվում միայն վերջին չորս թվանշանով։ Այն չի կարող գրել այդ դաշտերում, չի կարող վճարել կամ պատվեր տալ։ Այդ տեքստը գործարկման մաս կազմելով գնում է մեր AI մատակարարին և պահվում է ինչպես ցանկացած գործիքի արդյունք։ taf-ի կատարած յուրաքանչյուր փոփոխության համար արդյունքը պարունակում է նաև էջը փոփոխությունից առաջ և հետո՝ նույն կերպ թաքցված տեքստով։ Այս էջերից ոչ մի էկրանի պատկեր չի պահվում։ Այս էջերում կարող են երևալ այլ մարդկանց տվյալներ, օրինակ՝ ձեր հաճախորդների. KIFF-ն դրանք մշակում է ձեր անունից՝ որպես մշակող։"},
	"ka":    {"ჩვენი ბრაუზერი:", "როცა taf მუშაობს საიტზე თქვენი საკუთარი Chrome-ის გარეშე, მას შეუძლია გამოიყენოს ბრაუზერი, რომელსაც KIFF თქვენთვის უშვებს Amazon Web Services-ში ევროკავშირში (ირლანდია), მხოლოდ იმ საიტებზე, რომლებსაც მისი კავშირი ასახელებს. ყოველ კავშირს აქვს საკუთარი სესია, რომელიც იხურება, როცა taf-ის ნაბიჯი დასრულდება. როცა საიტი შესვლას მოითხოვს, თქვენ თვითონ შედიხართ, აპში ამ ბრაუზერის პირდაპირ ხედში. რასაც აკრეფთ, planque-ის, tafs-ის კავშირების სერვისის, გავლით მიდის ბრაუზერში და არასოდეს ინახება ან აღირიცხება ჟურნალში. შემდეგ საიტის cookie-ები ინახება დაშიფრული მხოლოდ ამ კავშირისთვის და იშლება, როცა მას გათიშავთ. taf ამ გვერდებს კითხულობს როგორც ტექსტს და ფორმის ველებს, პაროლის, ბარათისა და კოდის ველების მნიშვნელობების გარეშე, ხოლო ბარათის ნებისმიერი ნომერი ჩანს მხოლოდ ბოლო ოთხი ციფრით. მას არ შეუძლია ამ ველებში აკრეფა, გადახდა ან შეკვეთის გაკეთება. ეს ტექსტი გაშვების ნაწილად მიდის ჩვენს AI მომწოდებელთან და ინახება როგორც ნებისმიერი ხელსაწყოს შედეგი. taf-ის ყოველი ცვლილებისთვის შედეგი შეიცავს გვერდსაც ცვლილებამდე და მის შემდეგ, ასევე დაფარულ ტექსტად. ამ გვერდების არც ერთი ეკრანის სურათი არ ინახება. ამ გვერდებზე შეიძლება ჩანდეს სხვა ადამიანების მონაცემები, მაგალითად, თქვენი კლიენტების; KIFF მათ ამუშავებს თქვენი სახელით, როგორც დამმუშავებელი."},
	"sq":    {"Shfletuesi ynë:", "kur një taf punon në një sajt pa Chrome-in tuaj, mund të përdorë një shfletues që KIFF e ekzekuton për ju në Amazon Web Services në Bashkimin Evropian (Irlandë), vetëm në sajtet që rendit lidhja e tij. Çdo lidhje ka seancën e vet, që mbyllet kur hapi i taf-it përfundon. Kur një sajt kërkon të hyni, e bëni vetë, në një pamje të drejtpërdrejtë të atij shfletuesi në aplikacion. Ajo që shkruani kalon përmes planque, shërbimit të lidhjeve të tafs, te shfletuesi dhe nuk ruhet e nuk regjistrohet kurrë. Më pas, cookies e sajtit ruhen të enkriptuara vetëm për atë lidhje dhe fshihen kur e shkëputni. Taf-i i lexon ato faqe si tekst dhe fusha formularësh, pa vlerat e fushave të fjalëkalimit, kartës dhe kodit, dhe çdo numër karte shfaqet vetëm me katër shifrat e fundit. Nuk mund të shkruajë në ato fusha, as të paguajë, as të bëjë një porosi. Ai tekst shkon te ofruesi ynë i AI si pjesë e ekzekutimit dhe ruhet si rezultati i çdo mjeti. Për çdo ndryshim që bën një taf, rezultati përmban edhe faqen para dhe pas, si tekst i fshehur në të njëjtën mënyrë. Nuk ruhet asnjë pamje ekrani e këtyre faqeve. Këto faqe mund të tregojnë të dhëna të njerëzve të tjerë, si të klientëve tuaj; KIFF i përpunon për ju, si përpunues."},
	"sr":    {"Naš pregledač:", "kada taf radi na sajtu bez vašeg sopstvenog Chrome-a, može da koristi pregledač koji KIFF za vas pokreće u Amazon Web Services u Evropskoj uniji (Irska), samo na sajtovima koje navodi njegova veza. Svaka veza ima sopstvenu sesiju, koja se zatvara kada se korak tafa završi. Kada sajt traži prijavu, prijavljujete se sami, u prikazu uživo tog pregledača u aplikaciji. Ono što ukucate ide preko planque, usluge veza aplikacije tafs, do pregledača i nikada se ne čuva niti beleži u dnevnike. Kolačići sajta se zatim čuvaju šifrovani samo za tu vezu i brišu se kada je prekinete. Taf čita te stranice kao tekst i polja obrazaca, bez vrednosti polja za lozinke, kartice i kodove, a svaki broj kartice se vidi samo po poslednje četiri cifre. Ne može da kuca u ta polja, niti da plaća, niti da naruči. Taj tekst ide našem dobavljaču veštačke inteligencije kao deo izvršavanja i čuva se kao rezultat bilo kog alata. Za svaku promenu koju taf napravi, rezultat sadrži i stranicu pre i posle, kao tekst sakriven na isti način. Ne čuva se nijedan snimak ekrana tih stranica. Te stranice mogu da prikazuju podatke drugih ljudi, na primer vaših kupaca; KIFF ih obrađuje u vaše ime, kao obrađivač."},
	"ar":    {"متصفحنا:", "عندما يعمل taf على موقع دون متصفح Chrome الخاص بك، يمكنه استخدام متصفح تشغّله KIFF لك على Amazon Web Services في الاتحاد الأوروبي (أيرلندا)، فقط على المواقع التي يذكرها اتصاله. لكل اتصال جلسته الخاصة، وتُغلق عندما تنتهي خطوة الـ taf. عندما يطلب موقع تسجيل الدخول، تسجّل الدخول بنفسك، في عرض مباشر لذلك المتصفح داخل التطبيق. ما تكتبه يمر عبر planque، خدمة الاتصالات في tafs، إلى المتصفح، ولا يُحفظ ولا يُسجَّل أبدًا. بعد ذلك تُحفظ ملفات تعريف الارتباط الخاصة بالموقع مشفّرة لهذا الاتصال وحده، وتُحذف عندما تقطع الاتصال. يقرأ الـ taf تلك الصفحات كنص وحقول نماذج، دون قيم حقول كلمات المرور والبطاقات والرموز، ويظهر أي رقم بطاقة بآخر أربعة أرقام فقط. لا يمكنه الكتابة في تلك الحقول، ولا الدفع ولا تقديم طلب شراء. يذهب ذلك النص إلى مزوّد الذكاء الاصطناعي لدينا كجزء من التشغيل، ويُحفظ مثل نتيجة أي أداة. لكل تغيير يجريه الـ taf، تتضمن النتيجة أيضًا الصفحة قبل التغيير وبعده، كنص مُخفى بالطريقة نفسها. لا تُحفظ أي لقطة شاشة لهذه الصفحات. قد تُظهر هذه الصفحات بيانات أشخاص آخرين، مثل عملائك؛ وتعالجها KIFF نيابةً عنك، بصفتها معالِجًا."},
	"zh":    {"我們的瀏覽器：", "當 taf 不使用您自己的 Chrome 在網站上工作時，它可以使用 KIFF 為您在歐盟（愛爾蘭）的 Amazon Web Services 上執行的瀏覽器，且只在其連線列出的網站上使用。每個連線都有自己的工作階段，在 taf 的步驟完成時關閉。網站需要您登入時，由您自己在 App 中該瀏覽器的即時畫面裡登入。您輸入的內容經由 tafs 的連線服務 planque 傳到瀏覽器，絕不會被儲存或記錄。之後，網站的 Cookie 只為該連線加密保存，並在您中斷連線時刪除。taf 以文字和表單欄位讀取這些頁面，密碼、卡片和驗證碼欄位的值會被移除，任何卡號只顯示最後四碼。它無法在這些欄位中輸入，也無法付款或下單。這些文字會作為執行的一部分傳給我們的 AI 供應商，並像任何工具的結果一樣保存。taf 每做一次變更，結果中也會包含變更前後的頁面，以同樣方式遮蔽的文字呈現。這些頁面不會保留任何螢幕截圖。這些頁面可能顯示其他人的資料，例如您的客戶；KIFF 以處理者的身分代您處理這些資料。"},
	"th":    {"เบราว์เซอร์ของเรา:", "เมื่อ taf ทำงานบนเว็บไซต์โดยไม่มี Chrome ของคุณเอง ก็สามารถใช้เบราว์เซอร์ที่ KIFF เรียกใช้ให้คุณบน Amazon Web Services ในสหภาพยุโรป (ไอร์แลนด์) ได้ เฉพาะบนเว็บไซต์ที่การเชื่อมต่อระบุไว้เท่านั้น แต่ละการเชื่อมต่อมีเซสชันของตัวเอง ซึ่งจะปิดเมื่อขั้นตอนของ taf เสร็จสิ้น เมื่อเว็บไซต์ต้องให้คุณลงชื่อเข้าใช้ คุณจะลงชื่อเข้าใช้เองในมุมมองสดของเบราว์เซอร์นั้นในแอป สิ่งที่คุณพิมพ์จะผ่าน planque ซึ่งเป็นบริการเชื่อมต่อของ tafs ไปยังเบราว์เซอร์ และจะไม่ถูกจัดเก็บหรือบันทึกเลย จากนั้นคุกกี้ของเว็บไซต์จะถูกเก็บแบบเข้ารหัสสำหรับการเชื่อมต่อนั้นเท่านั้น และจะถูกลบเมื่อคุณยกเลิกการเชื่อมต่อ taf อ่านหน้าเหล่านั้นเป็นข้อความและช่องในแบบฟอร์ม โดยนำค่าของช่องรหัสผ่าน บัตร และรหัสออก และแสดงหมายเลขบัตรใดๆ เพียงสี่หลักสุดท้าย taf พิมพ์ลงในช่องเหล่านั้นไม่ได้ และชำระเงินหรือสั่งซื้อไม่ได้ ข้อความนั้นจะส่งไปยังผู้ให้บริการ AI ของเราเป็นส่วนหนึ่งของการทำงาน และจะถูกเก็บไว้เหมือนผลลัพธ์ของเครื่องมือใดๆ สำหรับการเปลี่ยนแปลงแต่ละครั้งที่ taf ทำ ผลลัพธ์จะมีหน้าก่อนและหลังการเปลี่ยนแปลงด้วย เป็นข้อความที่ปิดบังด้วยวิธีเดียวกัน จะไม่มีการเก็บภาพหน้าจอของหน้าเหล่านี้ หน้าเหล่านี้อาจแสดงข้อมูลของผู้อื่น เช่น ลูกค้าของคุณ KIFF ประมวลผลข้อมูลเหล่านั้นแทนคุณในฐานะผู้ประมวลผล"},
	"vi":    {"Trình duyệt của chúng tôi:", "khi một taf làm việc trên một trang web mà không dùng Chrome của chính bạn, nó có thể dùng một trình duyệt mà KIFF chạy cho bạn trên Amazon Web Services tại Liên minh châu Âu (Ireland), chỉ trên các trang mà kết nối của nó liệt kê. Mỗi kết nối có phiên riêng, được đóng khi bước của taf hoàn tất. Khi một trang cần bạn đăng nhập, bạn tự đăng nhập, trong chế độ xem trực tiếp của trình duyệt đó trong ứng dụng. Những gì bạn gõ đi qua planque, dịch vụ kết nối của tafs, đến trình duyệt, và không bao giờ được lưu hay ghi nhật ký. Sau đó cookie của trang được lưu ở dạng mã hóa chỉ cho kết nối đó, và bị xóa khi bạn ngắt kết nối. Taf đọc các trang đó dưới dạng văn bản và trường biểu mẫu, đã bỏ giá trị của các trường mật khẩu, thẻ và mã, và mọi số thẻ chỉ hiện bốn chữ số cuối. Nó không thể gõ vào các trường đó, không thể thanh toán hay đặt hàng. Văn bản đó được gửi đến nhà cung cấp AI của chúng tôi như một phần của lần chạy, và được lưu như kết quả của bất kỳ công cụ nào. Với mỗi thay đổi mà taf thực hiện, kết quả cũng chứa trang trước và sau, dưới dạng văn bản được che theo cùng cách. Không ảnh chụp màn hình nào của các trang này được lưu. Các trang này có thể hiển thị thông tin của người khác, chẳng hạn khách hàng của bạn; KIFF xử lý chúng thay mặt bạn, với tư cách bên xử lý."},
	"id":    {"Browser kami:", "saat taf bekerja di sebuah situs tanpa Chrome Anda sendiri, taf dapat memakai browser yang dijalankan KIFF untuk Anda di Amazon Web Services di Uni Eropa (Irlandia), hanya di situs yang tercantum di koneksinya. Setiap koneksi punya sesinya sendiri, yang ditutup saat langkah taf selesai. Saat situs meminta Anda masuk, Anda masuk sendiri, di tampilan langsung browser itu di aplikasi. Apa yang Anda ketik melewati planque, layanan koneksi tafs, ke browser, dan tidak pernah disimpan atau dicatat. Setelah itu cookie situs disimpan terenkripsi hanya untuk koneksi tersebut, dan dihapus saat Anda memutuskannya. Taf membaca halaman-halaman itu sebagai teks dan kolom formulir, tanpa nilai kolom kata sandi, kartu, dan kode, dan setiap nomor kartu hanya ditampilkan empat digit terakhirnya. Taf tidak bisa mengetik di kolom tersebut, tidak bisa membayar, dan tidak bisa membuat pesanan. Teks itu dikirim ke penyedia AI kami sebagai bagian dari proses, dan disimpan seperti hasil alat apa pun. Untuk setiap perubahan yang dibuat taf, hasilnya juga memuat halaman sebelum dan sesudah, sebagai teks yang disamarkan dengan cara yang sama. Tidak ada tangkapan layar halaman-halaman ini yang disimpan. Halaman-halaman ini dapat menampilkan data orang lain, seperti pelanggan Anda; KIFF memprosesnya atas nama Anda, sebagai pemroses."},
	"tr":    {"Tarayıcımız:", "bir taf, sizin kendi Chrome'unuz olmadan bir sitede çalıştığında, KIFF'in sizin için Avrupa Birliği'nde (İrlanda) Amazon Web Services üzerinde çalıştırdığı bir tarayıcıyı kullanabilir, yalnızca bağlantısının listelediği sitelerde. Her bağlantının kendi oturumu vardır ve taf'ın adımı bitince kapanır. Bir site giriş yapmanızı istediğinde, girişi uygulamadaki o tarayıcının canlı görünümünde kendiniz yaparsınız. Yazdıklarınız tafs'ın bağlantı hizmeti planque üzerinden tarayıcıya gider ve asla saklanmaz ya da günlüğe kaydedilmez. Ardından sitenin çerezleri yalnızca o bağlantı için şifrelenmiş olarak saklanır ve bağlantıyı kestiğinizde silinir. Taf bu sayfaları metin ve form alanları olarak okur; parola, kart ve kod alanlarının değerleri çıkarılır ve her kart numarası yalnızca son dört hanesiyle gösterilir. Bu alanlara yazamaz, ödeme yapamaz ve sipariş veremez. Bu metin, çalıştırmanın bir parçası olarak yapay zekâ sağlayıcımıza gider ve herhangi bir aracın sonucu gibi saklanır. Taf'ın yaptığı her değişiklik için sonuç, değişiklikten önceki ve sonraki sayfayı da aynı şekilde gizlenmiş metin olarak içerir. Bu sayfaların hiçbir ekran görüntüsü saklanmaz. Bu sayfalar, müşterileriniz gibi başka kişilerin bilgilerini gösterebilir; KIFF bunları sizin adınıza, veri işleyen olarak işler."},
}

// hostedBrowserNoScreenshot is each language's no-screenshot sentence in
// hostedBrowserText, exactly as written there, for withBrowserSwitches to swap.
var hostedBrowserNoScreenshot = map[string]string{
	"en":    "No screenshot of these pages is kept.",
	"de":    "Von diesen Seiten wird kein Screenshot aufbewahrt.",
	"es":    "No se guarda ninguna captura de estas páginas.",
	"fr":    "Aucune capture d'écran de ces pages n'est conservée.",
	"it":    "Non viene conservato alcuno screenshot di queste pagine.",
	"nl":    "Van deze pagina's wordt geen screenshot bewaard.",
	"pl":    "Żaden zrzut ekranu tych stron nie jest przechowywany.",
	"pt":    "Nenhuma captura de ecrã destas páginas é guardada.",
	"pt-br": "Nenhuma captura de tela dessas páginas é guardada.",
	"ko":    "이 페이지의 스크린샷은 보관하지 않습니다.",
	"ja":    "これらのページのスクリーンショットは保管しません。",
	"et":    "Nendest lehtedest ühtegi kuvatõmmist ei säilitata.",
	"lv":    "Netiek glabāts neviens šo lapu ekrānuzņēmums.",
	"el":    "Δεν φυλάσσεται κανένα στιγμιότυπο οθόνης αυτών των σελίδων.",
	"lt":    "Jokia šių puslapių ekrano kopija nesaugoma.",
	"cs":    "Žádný snímek obrazovky těchto stránek se neuchovává.",
	"sk":    "Žiadna snímka obrazovky týchto stránok sa neuchováva.",
	"sl":    "Nobenega posnetka zaslona teh strani ne hranimo.",
	"hu":    "Ezekről az oldalakról nem őrzünk képernyőképet.",
	"ro":    "Nu se păstrează nicio captură de ecran a acestor pagini.",
	"bg":    "Не се пази никаква екранна снимка на тези страници.",
	"hr":    "Ne čuva se nijedna snimka zaslona tih stranica.",
	"dz":    "ཤོག་ལེབ་འདི་ཚུ་གི་ གསལ་གཞི་པར་ཅི་ཡང་ མི་བཞག",
	"dv":    "މި ޕޭޖްތަކުގެ އެއްވެސް ސްކްރީންޝޮޓެއް ރައްކާ ނުކުރެވޭ.",
	"tg":    "Ягон акси экрани ин саҳифаҳо нигоҳ дошта намешавад.",
	"tk":    "Bu sahypalaryň hiç bir ekran suraty saklanmaýar.",
	"ur":    "ان صفحات کا کوئی اسکرین شاٹ نہیں رکھا جاتا۔",
	"hi":    "इन पेजों का कोई स्क्रीनशॉट नहीं रखा जाता।",
	"ta":    "இந்தப் பக்கங்களின் எந்தத் திரைப்பிடிப்பும் வைக்கப்படுவதில்லை.",
	"si":    "මෙම පිටුවල කිසිදු තිර රුවක් තබා නොගනී.",
	"lo":    "ບໍ່ມີການເກັບພາບໜ້າຈໍຂອງໜ້າເຫຼົ່ານີ້.",
	"km":    "គ្មានរូបថតអេក្រង់នៃទំព័រទាំងនេះត្រូវបានរក្សាទុកទេ។",
	"ne":    "यी पृष्ठहरूको कुनै स्क्रिनसट राखिँदैन।",
	"mn":    "Эдгээр хуудасны ямар ч дэлгэцийн зураг хадгалагдахгүй.",
	"mk":    "Не се чува ниту една слика од екранот на овие страници.",
	"ca":    "No es desa cap captura d'aquestes pàgines.",
	"he":    "לא נשמר שום צילום מסך של הדפים האלה.",
	"bn":    "এই পৃষ্ঠাগুলোর কোনো স্ক্রিনশট রাখা হয় না।",
	"az":    "Bu səhifələrin heç bir ekran görüntüsü saxlanmır.",
	"hy":    "Այս էջերից ոչ մի էկրանի պատկեր չի պահվում։",
	"ka":    "ამ გვერდების არც ერთი ეკრანის სურათი არ ინახება.",
	"sq":    "Nuk ruhet asnjë pamje ekrani e këtyre faqeve.",
	"sr":    "Ne čuva se nijedan snimak ekrana tih stranica.",
	"ar":    "لا تُحفظ أي لقطة شاشة لهذه الصفحات.",
	"zh":    "這些頁面不會保留任何螢幕截圖。",
	"th":    "จะไม่มีการเก็บภาพหน้าจอของหน้าเหล่านี้",
	"vi":    "Không ảnh chụp màn hình nào của các trang này được lưu.",
	"id":    "Tidak ada tangkapan layar halaman-halaman ini yang disimpan.",
	"tr":    "Bu sayfaların hiçbir ekran görüntüsü saklanmaz.",
}

// hostedBrowserCantPay is each language's sentence in hostedBrowserText that
// says the taf can't type into those fields, pay or place an order, exactly
// as written there, for withBrowserSwitches to swap when pay is on.
var hostedBrowserCantPay = map[string]string{
	"en":    "It can't type into those fields, and it can't pay or place an order.",
	"de":    "Er kann in diese Felder nichts eingeben, und er kann weder bezahlen noch eine Bestellung aufgeben.",
	"es":    "No puede escribir en esos campos, ni pagar ni hacer un pedido.",
	"fr":    "Il ne peut rien saisir dans ces champs, ni payer, ni passer une commande.",
	"it":    "Non può scrivere in quei campi, né pagare né fare un ordine.",
	"nl":    "Hij kan niet in die velden typen, en niet betalen of een bestelling plaatsen.",
	"pl":    "Nie może wpisywać niczego w te pola ani płacić, ani składać zamówień.",
	"pt":    "Não pode escrever nesses campos, nem pagar, nem fazer uma encomenda.",
	"pt-br": "Ele não pode digitar nesses campos, nem pagar, nem fazer um pedido.",
	"ko":    "이 필드에 입력할 수 없으며, 결제하거나 주문할 수 없습니다.",
	"ja":    "これらの項目に入力することはできず、支払いも注文もできません。",
	"et":    "Ta ei saa nendesse väljadesse kirjutada ega maksta ega tellimust esitada.",
	"lv":    "Tas nevar rakstīt šajos laukos, nevar maksāt un nevar veikt pasūtījumu.",
	"el":    "Δεν μπορεί να πληκτρολογήσει σε αυτά τα πεδία, ούτε να πληρώσει ή να κάνει παραγγελία.",
	"lt":    "Jis negali rašyti į tuos laukus, negali mokėti ir negali pateikti užsakymo.",
	"cs":    "Do těchto polí nemůže psát, nemůže platit ani zadat objednávku.",
	"sk":    "Do týchto polí nemôže písať, nemôže platiť ani zadať objednávku.",
	"sl":    "V ta polja ne more pisati, ne more plačati in ne more oddati naročila.",
	"hu":    "Ezekbe a mezőkbe nem írhat, nem fizethet, és nem adhat le rendelést.",
	"ro":    "Nu poate scrie în acele câmpuri, nu poate plăti și nu poate plasa o comandă.",
	"bg":    "Той не може да въвежда в тези полета, нито да плаща, нито да прави поръчка.",
	"hr":    "Ne može upisivati u ta polja, ne može plaćati ni naručivati.",
	"dz":    "ས་སྒོ་དེ་ཚུ་ནང་ ཡིག་དཔར་རྐྱབ་མི་ཚུགས་ དངུལ་སྤྲོད་ནི་དང་ བཀའ་རྒྱ་བཙུགས་ནི་ཡང་ མི་ཚུགས།",
	"dv":    "އެ ފީލްޑްތަކުގައި އޭނާއަށް ލިޔެވޭކަށް ނެތް، ފައިސާ ދައްކައެއް، އޯޑަރެއް ކުރެވޭކަށްވެސް ނެތް.",
	"tg":    "Он ба ин майдонҳо навишта наметавонад, пардохт карда наметавонад ва фармоиш дода наметавонад.",
	"tk":    "Ol bu meýdançalara ýazyp, töläp ýa-da sargyt edip bilmeýär.",
	"ur":    "وہ ان خانوں میں نہیں لکھ سکتا، نہ ادائیگی کر سکتا ہے اور نہ آرڈر دے سکتا ہے۔",
	"hi":    "वह उन फ़ील्ड में नहीं लिख सकता, न भुगतान कर सकता है, न ऑर्डर दे सकता है।",
	"ta":    "அந்தப் புலங்களில் அது தட்டச்சு செய்ய முடியாது, பணம் செலுத்தவோ ஆர்டர் செய்யவோ முடியாது.",
	"si":    "එයට එම ක්ෂේත්‍රවල ටයිප් කිරීමට, ගෙවීමට හෝ ඇණවුමක් කිරීමට නොහැක.",
	"lo":    "ມັນບໍ່ສາມາດພິມໃສ່ຊ່ອງເຫຼົ່ານັ້ນ, ບໍ່ສາມາດຈ່າຍເງິນ ຫຼື ສັ່ງຊື້ໄດ້.",
	"km":    "វាមិនអាចវាយក្នុងវាលទាំងនោះ មិនអាចបង់ប្រាក់ ឬដាក់ការបញ្ជាទិញបានទេ។",
	"ne":    "ऊ ती फिल्डमा टाइप गर्न, भुक्तानी गर्न वा अर्डर दिन सक्दैन।",
	"mn":    "Тэр эдгээр талбарт бичих, төлбөр хийх, захиалга өгөх боломжгүй.",
	"mk":    "Не може да пишува во тие полиња, ниту да плаќа, ниту да прави нарачка.",
	"ca":    "No pot escriure en aquests camps, ni pagar ni fer una comanda.",
	"he":    "הוא לא יכול להקליד בשדות האלה, וגם לא לשלם או לבצע הזמנה.",
	"bn":    "সে ওই ঘরগুলোতে টাইপ করতে, অর্থ পরিশোধ করতে বা অর্ডার দিতে পারে না।",
	"az":    "O, bu sahələrə yaza, ödəniş edə və ya sifariş verə bilməz.",
	"hy":    "Այն չի կարող գրել այդ դաշտերում, չի կարող վճարել կամ պատվեր տալ։",
	"ka":    "მას არ შეუძლია ამ ველებში აკრეფა, გადახდა ან შეკვეთის გაკეთება.",
	"sq":    "Nuk mund të shkruajë në ato fusha, as të paguajë, as të bëjë një porosi.",
	"sr":    "Ne može da kuca u ta polja, niti da plaća, niti da naruči.",
	"ar":    "لا يمكنه الكتابة في تلك الحقول، ولا الدفع ولا تقديم طلب شراء.",
	"zh":    "它無法在這些欄位中輸入，也無法付款或下單。",
	"th":    "taf พิมพ์ลงในช่องเหล่านั้นไม่ได้ และชำระเงินหรือสั่งซื้อไม่ได้",
	"vi":    "Nó không thể gõ vào các trường đó, không thể thanh toán hay đặt hàng.",
	"id":    "Taf tidak bisa mengetik di kolom tersebut, tidak bisa membayar, dan tidak bisa membuat pesanan.",
	"tr":    "Bu alanlara yazamaz, ödeme yapamaz ve sipariş veremez.",
}
