# Country sections (drafts)

One "Your country" page that both privacy policies (KIFF's `/privacy` and `/tafs/privacy`) link to, from
"International transfers" and "Your rights". Each country's section exists once, in English and in that country's
language. The two policies stay as they are; a section only adds what that country's law asks beyond them.

**Which text binds.** Each section is published in English and in its country's language. The English text binds,
except where local law requires the local-language text to bind (Quebec's Charter of the French language; any other
country so marked below). The page says so in both languages at its top.

These are drafts for the owner's read. Nothing here is served until it is built into `web/internal/pages`
and the owner has approved the text. Lines marked **[owner]** need a fact only the owner can give.

| File | Market | Status |
|---|---|---|
| `kr.en.md`, `kr.ko.md` | Korea (PIPA, AI Basic Act) | draft, live market |
| `us.en.md` | United States (CCPA/CPRA and the state laws) | draft |
| `ca.en.md`, `ca.fr.md` | Canada (PIPEDA, Quebec Law 25), en and fr-CA | draft |
| `au-nz.en.md` | Australia and New Zealand (APP, IPP) | draft |
| `sg.en.md` | Singapore (PDPA) | draft |
| `gb.en.md` | United Kingdom (UK GDPR, Data Protection Act 2018, PECR) | draft, not served: needs the owner's UK representative (Art. 27) and the transfer line's check (A3) |
| `mx.en.md`, `mx.es.md` | Mexico (LFPDPPP 2025), en and es (Mexico) | draft; [verify] whether the 2025 law reaches a controller with no establishment or means in Mexico, before it's served |
| `za.en.md` | South Africa (POPIA; 18+), English only | draft; [verify] whether POPIA reaches a responsible party not domiciled in South Africa that uses no means there (s. 3(1)(b)), and whether its information officer must then be registered with the Information Regulator (s. 55(2)), before it's served. **[owner]** 18+, as India and Brazil |
| `my.en.md`, `my.ms.md` | Malaysia (PDPA 2010, amended 2024), en and ms (the notice must be in both, s. 7(3)) | draft; the Act reaches a controller not established in Malaysia only where it uses equipment in Malaysia for processing, other than for transit (s. 2(2)(b)), and such a controller names a representative established in Malaysia (s. 2(3)); [verify] that no part of KIFF's processing runs on equipment in Malaysia: KIFF is hosted in Ireland, and the one /subprocessors row that names Asia is Anthropic's ("inference may run in … Asia"), which isn't in use now, so this is re-read when it is; if any does, the representative is named and the DPO's appointment is notified to the Commissioner (s. 12A(3)) before it's served |
| `ch.en.md`, `ch.de.md`, `ch.fr.md`, `ch.it.md` | Switzerland (FADP 2023 and its Ordinance), en, de, fr and it | draft; [verify] that each US recipient's agreement carries the Swiss adaptation of the standard contractual clauses (FADP Art. 16(2)(d)), or its Swiss–US Data Privacy Framework certification (the US is adequate for certified recipients only: Ordinance Annex 1, as amended by the Federal Council on 14 Aug 2024, in force 15 Sep 2024), before it's served. No representative: Art. 14 asks for one only with large-scale, regular, high-risk processing |
| `ng.en.md` | Nigeria (Data Protection Act 2023; 18+), English only | draft. The Act reaches KIFF: s. 2(2)(c) covers a controller not in Nigeria that processes data of people in Nigeria. 18+, since a child needs a parent's consent with age verification (s. 31) and the apps have neither; tafs's `ages.json` already has `NG: 18`. A breach goes to the Commission within 72 hours (s. 40(2)). Registration: the General Application and Implementation Directive 2025 (GAID), Schedule 7, para. 1(1)(a), designates as of major importance any controller with a filing system that processes the data of more than 200 people in six months, and para. 3 sets the tier by count (over 200: OHL, renewed yearly; over 1,000: EHL; over 5,000, or a multinational: UHL, with a yearly compliance audit return); a controller of major importance registers (s. 44) and designates a DPO (s. 32). **[owner]** the count of people in Nigeria in six months, and [verify] whether serving them online is "operating in Nigeria" under s. 65's definition. §5's "without undue delay" is the Act's own measure (s. 34(1)(d), (2)); neither the Act nor the GAID sets a number of days. §6 follows s. 40(3)–(4) and GAID Art. 33(3): the people at high risk are told at once, directly, or by a public announcement if that isn't feasible, with a point of contact. GAID Art. 27(3)'s list of notice content (a)–(j) is met by §§1, 2, 5 and 8 with the two policies, given that [verify] KIFF's policy names the means of processing (item (e)) |
| `ke.en.md` | Kenya (Data Protection Act 2019; 18+), English only | draft. The Act reaches KIFF: s. 4(b)(ii) covers a controller not in Kenya that processes data of people located there. 18+, since a child (under 18) needs a parent's consent and age verification (s. 33) and the apps have neither; tafs's `ages.json` already has `KE: 18`. §2's security sentence (s. 29(f)) repeats KIFF's policy section 11 word for word and claims nothing more, given inc-2026-12-05-dpa-claims: it changes when section 11 does. Response periods from the Data Protection (General) Regulations 2021, regs. 9(4), 10(4)–(5), 11(3) and (6), 12. **[owner]** registration with the Data Commissioner: the Registration Regulations 2021, reg. 13(2), exempt only a controller with turnover below KES 5 million **and** fewer than 10 employees (KIFF's business isn't on the Third Schedule's list). [verify] whether s. 48(a) asks KIFF to give the Commissioner proof of its safeguards before transfers |
| `uy.en.md`, `uy.es.md` | Uruguay (Ley 18.331, as amended to 2022), en and es | draft. **5 business days** to answer access and correction (Arts. 14, 15), the shortest of any section: privacy@ must be able to meet it before this is served. The law reaches KIFF: Ley 19.670 Art. 37(A) covers a controller not established in Uruguay that offers services to its inhabitants (a local representative is asked only under (C), means in the country). A breach is told to the people affected and the URCDP at once, in detail, with what we do about it (19.670 Art. 38): the incident runbook must say so. A data protection officer is needed only for large volumes of data (Art. 40); not KIFF today. [verify] whether the database must be registered with the URCDP (Art. 29), and whether the US transfers need the URCDP's authorization or rest on Art. 23(B), the contract with the person |
| `ec.en.md`, `ec.es.md` | Ecuador (LOPDP 2021), en and es | draft; the law reaches a controller not established in Ecuador that offers to people there (Art. 3(3)). **[owner]** a telephone number for KIFF, which the notice must give (Art. 12(8)). [verify] whether the Superintendencia has declared the EU adequate (Art. 56), and else that the subprocessor agreements meet Art. 57; whether 10 business days (Art. 62) or 15 days (Arts. 13–15) governs each right; and the Registro Nacional (Art. 51) and the 5-day breach notice (Art. 43) |
| `pe.en.md`, `pe.es.md` | Peru (Ley 29733 and its 2024 regulation, DS 016-2024-JUS, in force 31 Mar 2025), en and es | draft. The regulation reaches KIFF: Art. III(3.1) covers a controller not in Peru that offers to people there. Response periods from Art. 69 (business days, Art. 2(8)), extendable once by Art. 71; portability from Art. 76. A breach that exposes large volumes, many people or sensitive data goes to the ANPD within 48 hours (Art. 34.1; the incident runbook must say so). [verify] whether KIFF's database and its transfers abroad must be registered with the ANPD (Arts. 42–44), and whether a data protection officer is required |
| `co.en.md`, `co.es.md` | Colombia (Ley 1581 de 2012; 18+), en and es | draft; **[owner]** a telephone number for KIFF, which the notice must give (Art. 12, the controller's address and telephone); [verify] whether the law reaches a controller not established in Colombia that collects through devices there (Art. 2, as the SIC reads it), and whether the transfer line should name the SIC's adequacy list, before it's served. **[owner]** 18+, as India and Brazil |
| `in.en.md` | India (DPDP Act and Rules; 18+) | draft |
| `br.en.md`, `br.pt.md` | Brazil (LGPD, ECA Digital; 18+), en and pt-BR | draft |
| `jp.en.md`, `jp.ja.md` | Japan (APPI), en and ja | draft |
| `sv.en.md`, `sv.es.md` | El Salvador (Ley para la Protección de Datos Personales 2024), en and es | served (ruling B) |
| `ni.en.md`, `ni.es.md` | Nicaragua (Ley 787 de 2012), en and es | served (ruling B) |
| `sm.en.md`, `sm.it.md` | San Marino (Legge 171/2018), en and it | served (ruling B) |
| `cm.en.md`, `cm.fr.md` | Cameroon (Loi 2024/017), en and fr | served (ruling B) |
| `jp-tokushoho.en.md`, `jp-tokushoho.ja.md` | Japan: the seller notice under the Act on Specified Commercial Transactions (特定商取引法に基づく表記), linked from the JP store listings and the app's purchase screen | served at /legal/japan and /legal/japan/ja: the responsible person as the e-Business Register gives it; credits don't expire; prices as each item shows them in yen at purchase |
| `mc.en.md`, `mc.fr.md` | Monaco (Loi 1.565), en and fr | served (ruling B); says no representative yet. Monaco opens only once the owner appoints one and its name and address replace that line |
| `tr.en.md`, `tr.tr.md` | Türkiye (KVKK 6698), en and tr | served with batch 3 (kiff/cloud#80); says no representative yet |
| `bn.en.md` | Brunei (Personal Data Protection Order 2025), English only (English meets the rule); the transfer basis for Estonia, Ireland and the United States | served with batch 5 |
| `lk.en.md`, `lk.si.md`, `lk.ta.md` | Sri Lanka (PDPA No. 9 of 2022, amended by Act No. 22 of 2025; main provisions from 1 January 2027), en, si and ta | served with batch 6 |
| `tj.en.md`, `tj.tg.md` | Tajikistan (Law on Personal Data Protection No. 1537 of 2018), en and tg; the consent route for transfers | served with batch 6 |
| `tm.en.md`, `tm.tk.md` | Turkmenistan (Law "On Information about Private Life and its Protection", 20 March 2017), en and tk; consent and the transfer rule | draft, not served: Turkmenistan is held until Turkmen ships (kiff/tafs#1767). Two **[owner]** lawyer checks: no local copy required, and the authority's name |
| `id.en.md`, `id.id.md` | Indonesia (UU PDP 27/2022), en and id | served with batch 3 (kiff/cloud#80); says KIFF isn't registered as an electronic system yet |
| `th.en.md`, `th.th.md` | Thailand (PDPA 2019), en and th | served with batch 3 (kiff/cloud#80); says no representative yet |
| `vn.en.md`, `vn.vi.md` | Vietnam (Decree 13/2023, Law on Personal Data Protection 2025), en and vi | served with batch 3 (kiff/cloud#80) |
| `tw.en.md`, `tw.zh.md` | Taiwan (PDPA), en and zh (Traditional Chinese) | served with batch 3 (kiff/cloud#80) |
| `sa.en.md`, `sa.ar.md` | Saudi Arabia (PDPL), en and ar; says no representative yet | served with batch 3 (kiff/cloud#80) |
| `ae.en.md`, `ae.ar.md` | United Arab Emirates (Federal Decree-Law 45/2021), en and ar | served with batch 3 (kiff/cloud#80) |
| `qa.en.md`, `qa.ar.md` | Qatar (Law 13/2016), en and ar | served with batch 3 (kiff/cloud#80) |
| `bh.en.md`, `bh.ar.md` | Bahrain (Law 30/2018), en and ar | served with batch 3 (kiff/cloud#80) |
| `eg.en.md`, `eg.ar.md` | Egypt (Law 151/2020), en and ar; says no transfer licence yet | served with batch 3 (kiff/cloud#80) |
| `om.en.md`, `om.ar.md` | Oman (Royal Decree 6/2022), en and ar | served with batch 3 (kiff/cloud#80) |
| `jo.en.md`, `jo.ar.md` | Jordan (Law 24/2023), en and ar | served with batch 3 (kiff/cloud#80) |
| `lb.en.md`, `lb.ar.md` | Lebanon (Law 81/2018), en and ar | served with batch 3 (kiff/cloud#80) |
| `mr.en.md`, `mr.ar.md` | Mauritania (Law 2017-020), en and ar | served with batch 3 (kiff/cloud#80) |
| `md.en.md`, `md.ro.md` | Moldova (Law 195/2024), en and ro; says we have no representative (the EEA exemption, per the authority's guidance) | served with its own PR |
| `rs.en.md`, `rs.sr.md` | Serbia (Law on Personal Data Protection, 87/2018), en and sr (Latin); says no representative yet | served with kiff/cloud's Serbia and Albania PR |
| `al.en.md`, `al.sq.md` | Albania (Law 124/2024), en and sq; says no representative yet | served with kiff/cloud's Serbia and Albania PR |

Also here: `../region.md`, the refusal words and the terms clause for "where KIFF is available", in 8 languages.
