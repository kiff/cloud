package words

import "strconv"

// European Portuguese Card lines (formal, as its other lines). The call
// is feminine: "a 21.ª". Thousands and the euro take a non-breaking space.
func init() {
	pt.Cards = Cards{
		Money: MoneyStyle{Thousands: " ", CurrencyAfter: true, CurrencyGap: " "}, NoCurrency: "(sem moeda)",

		UpToEach:    func(amount string) string { return "até " + amount + " por chamada" },
		AtMost:      func(total string) string { return "ou seja, no máximo " + total },
		PhoneNotice: "Quem liga tem de saber que uma IA atende esta linha, quem é o responsável e como contactá-lo, para que são atendidas as chamadas, como são guardadas e que direitos tem. Ao aprovar, confirma que publica esse aviso antes de divulgar o número.",
		PhoneClaim: func(number, credits string) string {
			return number + ": " + credits + " créditos por mês, até o devolver. O seu sim reserva este número, uma vez: a quantia do primeiro mês fica retida e só é cobrada quando ele for seu."
		},
		PhoneRelease: func(number string) string {
			return "Devolver " + number + " pergunta-lhe sempre e não pode ser anulado."
		},
		PhoneClaimName:    "Obter um número de telefone",
		Suggested:         func(term string) string { return "Sugestão do Coach: " + term },
		Needed:            func(term string) string { return "Necessário para o que pediu: " + term },
		FromWords:         func(quote, term string) string { return "As suas palavras " + quote + ": " + term },
		PhoneReleaseName:  "Devolver um número de telefone",
		LabelSep:          ": ",
		ListSep:           ", ",
		MoreAsksFirst:     "; acima disso, pergunta-lhe primeiro",
		ThenAsks:          ", depois pergunta-lhe",
		MoreRefused:       "; acima disso, é recusado",
		ThenRefused:       ", depois as chamadas são recusadas",
		EachCallAsks:      "Cada chamada pergunta-lhe primeiro",
		AccessCallAsks:    "Uma chamada que daria acesso a alguém pergunta-lhe primeiro",
		AccessCallRefused: "Uma chamada que daria acesso a alguém é recusada",
		EachCallRefused:   "Cada chamada é recusada",
		NoAnswerMinutes: func(n int64) string {
			if n == 1 {
				return "Se não responder dentro de 1 minuto, nada é feito."
			}
			return "Se não responder dentro de " + pt.Count(n) + " minutos, nada é feito."
		},
		NoAnswerHours: func(n int64) string {
			if n == 1 {
				return "Se não responder dentro de 1 hora, nada é feito."
			}
			return "Se não responder dentro de " + pt.Count(n) + " horas, nada é feito."
		},
		NoAnswerDays: func(n int64) string {
			if n == 1 {
				return "Se não responder dentro de 1 dia, nada é feito."
			}
			return "Se não responder dentro de " + pt.Count(n) + " dias, nada é feito."
		},
		GroupGoesAhead:       "avança sem perguntar",
		GroupAsksFirst:       "pergunta-lhe primeiro",
		GroupHandsToYou:      "passa-lhe a si",
		GroupCant:            "não pode",
		CatRead:              "Ler ou navegar, incluindo páginas de resultados",
		CatSearch:            "Pesquisar na caixa do site, ou filtrar",
		CatChange:            "Alterar algo",
		CatSend:              "Enviar ou publicar",
		CatIdentity:          "Início de sessão ou identidade",
		CatDataOut:           "Dados que saem",
		CatMoney:             "Dinheiro",
		LineUnclearAsks:      "Se não conseguir saber o que um passo faria, pergunta-lhe primeiro.",
		LineUnclearCant:      "Se não conseguir saber o que um passo faria, não o faz.",
		LineClosedCant:       "Não pode enviar, alterar nem partilhar mais nada.",
		LineClosedCantAll:    "Não pode enviar, alterar nem partilhar nada.",
		KindYouSaidUndoable:  func(tool string) string { return "Disse que «" + tool + "» pode ser desfeito." },
		KindYouSaidOnlyReads: func(tool string) string { return "Disse que «" + tool + "» só lê." },
		KindYouSaidNoDelete:  func(tool string) string { return "Disse que «" + tool + "» só altera, não apaga." },
		KindRunsOnItsOwn:     "Faz sozinho, para esta tarefa.",
		KindAsksEachTime:     "Pergunta-lhe de cada vez.",
		CoachOwnToolsTitle:   "As ferramentas do Coach",
		CoachOwnToolsLine:    "As ferramentas que o KIFF lista para o Coach, agora e à medida que a lista cresce, e só destes tipos: ler (os seus tafs, as respetivas execuções, os planos à venda, páginas web públicas e o ecrã desta app enquanto o Coach a usa por si); preparar (alterações a um taf, etiquetas, missões e notas sobre o seu negócio guardadas na sua conta); experimentar uma versão sem enviar nada; e pausar ou parar um taf, o que lhe é perguntado de cada vez. Com elas, o Coach nunca envia, paga nem apaga nada, nunca partilha os seus dados fora da sua conta nem põe uma versão em funcionamento.",
		CoachToolAdded: func(tool string) string {
			return "A KIFF adicionou «" + tool + "» às ferramentas do Coach, dos tipos que assinou, sem nova assinatura. Nada mais mudou no Card."
		},
		CallCount: func(n int64) string {
			if n == 1 {
				return "1 chamada"
			}
			return pt.Count(n) + " chamadas"
		},
		WindowAmount: map[string]string{"calendar_day": "no total por dia", "rolling_24h": "em qualquer período de 24 horas",
			"rolling_1h": "em qualquer período de uma hora", "rolling_7d": "em qualquer período de 7 dias", "lifetime": "no total"},
		WindowCount: map[string]string{"calendar_day": "por dia", "rolling_24h": "em qualquer período de 24 horas",
			"rolling_1h": "em qualquer período de uma hora", "rolling_7d": "em qualquer período de 7 dias", "lifetime": "no total"},
		ForEach: func(item string) string { return "por cada " + item },

		Ordinal: func(n int64) string { return strconv.FormatInt(n, 10) + ".ª" },
		WouldBe: func(limit, ordinal string) string { return limit + ": esta seria a " + ordinal },
		WouldBeFor: func(limit, ordinal, value string) string {
			return limit + ": esta seria a " + ordinal + " para " + value
		},
		OverCalls: func(limit int64, ordinal string) string {
			return "Acima do seu limite de " + pt.Count(limit) + " chamadas: esta seria a " + ordinal
		},
		KiffStopAsks:    "Se algum dia correr muitas mais vezes do que o habitual, o KIFF pergunta-lhe primeiro.",
		KiffStopRefused: "Se algum dia correr muitas mais vezes do que o habitual, o KIFF para-o.",
		OverSafetyCeiling: func(limit int64, ordinal string) string {
			return "Acima do teto de segurança do KIFF (" + pt.Count(limit) + " chamadas por dia): esta seria a " + ordinal
		},
		OverForOneCall:  func(amount, limit string) string { return amount + " ultrapassa o limite de " + limit + " por chamada" },
		OverTheTotal:    func(amount, limit string) string { return amount + " ultrapassaria o total de " + limit },
		OutsideCard:     "Fora do Card",
		OverActionLimit: "Acima do limite do Card para uma ação",
		OverCardTotal:   "Acima do total do Card",
		NotCardResource: "Não é um dos recursos do Card",

		PendingCalls: func(calls int) string {
			if calls == 1 {
				return "1 delas é uma chamada que a ferramenta recusou. Conta até o KIFF poder confirmar que nada aconteceu."
			}
			return pt.Count(int64(calls)) + " delas são chamadas que a ferramenta recusou. Contam até o KIFF poder confirmar que nada aconteceu."
		},
		PendingNoUnit: func(calls int) string {
			return "Uma parte vem de " + ptRefused(calls) + ". Conta até o KIFF poder confirmar que nada se moveu."
		},
		PendingAmount: func(amount string, calls int) string {
			return amount + " vêm de " + ptRefused(calls) + ". Conta até o KIFF poder confirmar que nada se moveu."
		},

		CardOf:                func(label string) string { return "Card de " + label },
		TafCard:               "O Card do taf",
		OpensMoney:            "Pode movimentar dinheiro",
		OpensDelete:           "Pode eliminar",
		OpensIrreversible:     "Pode fazer o que não pode ser desfeito",
		OnlyWhen:              func(arg, value string) string { return "só se " + arg + " for " + value + "" },
		OnlyTo:                func(list string) string { return "só para: " + list },
		OnlyOneOf:             func(arg, list string) string { return "só se " + arg + " for um destes: " + list },
		BuysAsks:              "Compras: pergunta-lhe sempre",
		BuysWithin:            "Compra dentro destes limites sem lhe perguntar",
		PerPurchase:           func(amount string) string { return "até " + amount + " por compra" },
		PerDayBuys:            func(amount string) string { return "até " + amount + " por dia" },
		PerWeekBuys:           func(amount string) string { return "até " + amount + " em qualquer período de 7 dias" },
		PerMonthBuys:          func(amount string) string { return "até " + amount + " em qualquer período de 30 dias" },
		FillsInToBuy:          "para comprar, preenche e clica sozinho nas páginas da loja, mas num formulário que peça os seus dados pergunta-lhe",
		BuysAloneUpTo:         func(amount string) string { return "Compra até " + amount + " por compra sem lhe perguntar" },
		PurchasePastAsks:      "acima de qualquer um destes limites, pergunta-lhe sempre",
		PurchaseNewShop:       "na primeira vez numa loja onde ainda não comprou, pergunta-lhe",
		PurchaseOwnStop:       "acima do limite de segurança próprio do KIFF para o dia, pergunta-lhe",
		PurchaseOverRefusedAt: func(amount string) string { return "uma compra acima de " + amount + " é recusada" },
		PurchasesADay: func(n int64) string {
			if n == 1 {
				return "1 compra por dia"
			}
			return "" + pt.Count(n) + " compras por dia"
		},
		PurchasesAnHour: func(n int64) string {
			if n == 1 {
				return "1 compra em qualquer período de uma hora"
			}
			return "" + pt.Count(n) + " compras em qualquer período de uma hora"
		},
		AtShops:        func(list string) string { return "só estes tipos de loja: " + list + "" },
		DeliversOnlyTo: func(address string) string { return "entrega só em: " + address },
		BuysOnlyAtOne: func(shop string) string {
			return "pergunta antes de comprar em qualquer lado que não seja " + shop + " ou um dos seus próprios endereços"
		},
		BuysOnlyAtSeveral: func(list string) string {
			return "pergunta antes de comprar em qualquer lado que não seja " + list + " ou um dos endereços próprios de uma delas"
		},
		OrdersFor:       func(who string) string { return "encomenda em nome de: " + who },
		InvoicesTo:      func(who string) string { return "faturas em nome de: " + who },
		TypedNotChecked: "os dados do comprador e da fatura são preenchidos no pagamento, sem verificação na página da loja",
		PriceUpTo: func(amount, reasons string) string {
			return "pode custar até " + amount + " mais do que o mostrado, para cobrir " + reasons + ""
		},
		ShopKinds:           map[string]string{"stationery_stores_office_and_school_supply_stores": "papelarias", "stationary_office_supplies_printing_and_writing_paper": "lojas de material de escritório e papel", "book_stores": "livrarias", "electronics_stores": "lojas de eletrónica", "grocery_stores_supermarkets": "mercearias e supermercados"},
		PurchaseOverRefused: "uma compra acima de um limite é recusada",
		PriceReasons:        map[string]string{"shipping": "o envio", "tax": "os impostos"},
		PaysOnly:            func(list string) string { return "paga apenas destas formas, por esta ordem: " + list },
		PayWays:             map[string]string{"shop_system": "um cartão criado só para esta encomenda, através do próprio sistema da loja", "card_on_page": "um cartão criado só para esta encomenda, na página da loja", "chrome_ready": "pronto no seu Chrome, e paga com o seu próprio cartão", "shop_page": "a página da loja, aberta para pagar pessoalmente"},
	}
}

func ptRefused(n int) string {
	if n == 1 {
		return "1 chamada que a ferramenta recusou"
	}
	return pt.Count(int64(n)) + " chamadas que a ferramenta recusou"
}
