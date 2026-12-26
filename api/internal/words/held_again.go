package words

// askedAgain is what a waiting question says once another run asked for the
// very same call: it stays one question, and a yes does it once. Two runs that
// mean two things look the same from outside (the same amount to the same
// person, twice), so its person is told here, before they answer, and never
// finds out later that one of two wasn't done. It goes after the reason the
// call waits for, so it starts with a capital and has no full stop, as the
// reason does.
var askedAgain = map[*Words]string{
	&en: "Asked for again while it waited: a yes does it once",
	&de: "Erneut angefragt, während es wartete: Ein Ja führt es einmal aus",
	&es: "Pedido otra vez mientras esperaba: un sí lo hace una sola vez",
	&fr: "Redemandé pendant l'attente : un oui le fait une seule fois",
	&it: "Richiesto di nuovo mentre era in attesa: un sì lo fa una volta sola",
	&nl: "Opnieuw gevraagd terwijl het wachtte: één ja voert het één keer uit",
	&pl: "Poproszono ponownie w czasie oczekiwania: jedno „tak” wykona to raz",
	&pt: "Pedido de novo enquanto esperava: um sim fá-lo uma só vez",
}

var askedAgainVariant = map[Lang]string{
	"pt-BR": "Pedido de novo enquanto esperava: um sim faz isso uma vez só",
	"ar":    "طُلب مرة أخرى أثناء الانتظار: الموافقة تنفّذه مرة واحدة",
	"az":    "Gözləyərkən yenidən istənildi: bir razılıq onu bir dəfə icra edir",
	"bg":    "Поискано отново, докато чакаше: едно „да“ го изпълнява веднъж",
	"bn":    "অপেক্ষার সময় আবার চাওয়া হয়েছে: একবার হ্যাঁ বললে এটি একবারই হয়",
	"ca":    "Demanat un altre cop mentre esperava: un sí ho fa una sola vegada",
	"cs":    "Během čekání vyžádáno znovu: jedno ano to provede jednou",
	"dv":    "މަޑުކޮށްގެން އޮއްވާ އަލުން އެދިއްޖެ: އެއް އާއެކަކުން މިކަން ކުރެވޭނީ އެއްފަހަރު",
	"el":    "Ζητήθηκε ξανά όσο περίμενε: ένα ναι το κάνει μία φορά",
	"et":    "Ootamise ajal küsiti uuesti: üks jah teeb selle ühe korra",
	"he":    "התבקש שוב בזמן ההמתנה: אישור אחד מבצע את זה פעם אחת",
	"hi":    "इंतज़ार के दौरान फिर से माँगा गया: एक हाँ से यह एक ही बार होता है",
	"hr":    "Zatraženo ponovno dok je čekalo: jedno da to izvršava jednom",
	"hu":    "Várakozás közben újra kérték: egy igen egyszer hajtja végre",
	"hy":    "Սպասելու ընթացքում կրկին խնդրվել է. մեկ այոն դա անում է մեկ անգամ",
	"id":    "Diminta lagi saat menunggu: satu ya melakukannya satu kali",
	"ja":    "待っている間にもう一度求められました：承認しても実行は1回だけです",
	"ka":    "მოლოდინისას ხელახლა მოითხოვეს: ერთი თანხმობა ამას ერთხელ ასრულებს",
	"km":    "បានស្នើម្ដងទៀតពេលកំពុងរង់ចាំ៖ ការយល់ព្រមមួយធ្វើវាតែម្ដង",
	"ko":    "기다리는 동안 다시 요청됨: 승인하면 한 번만 실행됩니다",
	"lo":    "ຖືກຂໍອີກຄັ້ງໃນລະຫວ່າງລໍຖ້າ: ການອະນຸມັດຄັ້ງດຽວເຮັດມັນພຽງເທື່ອດຽວ",
	"lt":    "Laukiant paprašyta dar kartą: vienas taip tai atlieka vieną kartą",
	"lv":    "Gaidīšanas laikā lūgts vēlreiz: viens jā to izdara vienu reizi",
	"mk":    "Побарано повторно додека чекаше: едно да го извршува еднаш",
	"mn":    "Хүлээж байх хооронд дахин хүссэн: нэг зөвшөөрөл үүнийг нэг л удаа хийнэ",
	"ne":    "पर्खिरहेको बेला फेरि मागियो: एक पटक हो भन्दा यो एक पटक मात्र हुन्छ",
	"ro":    "Cerut din nou în timp ce aștepta: un da îl face o singură dată",
	"si":    "රැඳී සිටින අතරතුර නැවත ඉල්ලා ඇත: එක් එකඟතාවකින් මෙය එක් වරක් පමණක් සිදු වේ",
	"dz":    "སྒུག་སྡོད་པའི་སྐབས་ ལོག་སྟེ་ཞུ་ཡི: ཨིན་ཟེར་མི་ཚར་གཅིག་གིས་ འདི་ ཚར་གཅིག་རྐྱངམ་ཅིག་ འབདཝ་ཨིན",
	"sk":    "Počas čakania vyžiadané znova: jedno áno to vykoná raz",
	"sl":    "Med čakanjem znova zahtevano: en da to izvede enkrat",
	"sq":    "U kërkua sërish ndërsa priste: një po e bën një herë",
	"sr":    "Zatraženo ponovo dok je čekalo: jedno da to izvršava jednom",
	"ta":    "காத்திருக்கும்போது மீண்டும் கேட்கப்பட்டது: ஒரு ஒப்புதல் இதை ஒரு முறை மட்டுமே செய்யும்",
	"tg":    "Ҳангоми интизорӣ бори дигар дархост шуд: як розигӣ онро як бор иҷро мекунад",
	"th":    "มีการขออีกครั้งระหว่างที่รอ: การอนุมัติครั้งเดียวจะทำเพียงครั้งเดียว",
	"tk":    "Garaşýarka täzeden soraldy: bir razylyk ony bir gezek ýerine ýetirýär",
	"tr":    "Beklerken yeniden istendi: tek bir onay bunu bir kez yapar",
	"ur":    "انتظار کے دوران دوبارہ مانگا گیا: ایک ہاں سے یہ ایک ہی بار ہوتا ہے",
	"vi":    "Được yêu cầu lại trong lúc chờ: một lần đồng ý chỉ thực hiện một lần",
	"zh":    "等待期間再次提出要求：核准後只會執行一次",
}

// HeldAskedAgain is w's line for a held call another run asked for too while
// it waited. Every language KIFF writes to people in has one.
func (w *Words) HeldAskedAgain() string { return heldLine(askedAgain, askedAgainVariant, w) }
