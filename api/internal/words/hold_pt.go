package words

import "fmt"

// The held purchase's sheet in this language.
func init() {
	pt.PurchaseHold = PurchaseHold{
		HoldBuyFrom:   func(shop string) string { return fmt.Sprintf("Comprar em %s", shop) },
		HoldPrompt:    func(shop, total string) string { return fmt.Sprintf("Comprar em %s · %s", shop, total) },
		HoldTotalNote: "Com envio e IVA, como a página de pagamento o mostra",
		HoldShowMore:  "Mostrar mais",
		HoldShowLess:  "Mostrar menos",
		HoldGrant: func(max string) string {
			return fmt.Sprintf("Um cartão para esta compra: até %s, nesta loja, usado uma vez.", max)
		},
		HoldBuysNow:             "Compra agora. Se a loja não o aceitar em 15 minutos, nada é comprado.",
		HoldNothingUntil:        "Nada é comprado antes de aprovar.",
		HoldReasonOutsideLimits: "Está fora dos limites do seu Card.",
		HoldReasonAsksEachTime:  "O seu Card pergunta-lhe sempre.",
		HoldReasonAgain:         "É a mesma compra que outra nesta tarefa.",
		HoldBoughtFor:           func(shop string) string { return fmt.Sprintf("Vendido por %s, comprado para si por tafs.", shop) },
		HoldUnderCard:           func(card string) string { return fmt.Sprintf("Com o seu Card «%s».", card) },
		HoldStatement:           func(name string) string { return fmt.Sprintf("O seu extrato vai mostrar «%s».", name) },
		HoldStatementUnknown:    "O nome no seu extrato ainda não é conhecido.",
		HoldShipping:            "Envio",
		HoldVATIncluded:         "IVA incluído",
		HoldVATOnTop:            "+ IVA",
		HoldPriceRule: func(amount, reasons string) string {
			return fmt.Sprintf("Pode subir até mais %s por %s.", amount, reasons)
		},
		HoldAnd:           " e ",
		HoldDeliversTo:    func(address string) string { return fmt.Sprintf("Entrega em: %s", address) },
		HoldShopFormSays:  func(address string) string { return fmt.Sprintf("O formulário da loja indica: %s", address) },
		DeliveryElsewhere: "A loja quer entregar noutro endereço que não o que guardou; nada foi comprado.",
		DeliveryUnread:    "tafs não consegue confirmar o endereço de entrega nesta página; nada foi comprado.",
		DeliveryNoAddress: "Este Card não tem endereço de entrega: adicione um ao Card.",
		PurchasesNotInCountry: func(country string) string {
			return fmt.Sprintf("Os Cards que compram ainda não estão disponíveis para o país da sua empresa (%s).", country)
		},
		PurchasesNotForAccount: "Os Cards que compram ainda não estão disponíveis para esta conta.",
		PurchasesNotSetUp:      "Os Cards que compram ainda não estão configurados para esta conta.",
		HoldOrderTitle:         "Encomendar e pagar",
		HoldOrderAction:        func(total string) string { return "Encomendar e pagar " + total },
		HoldAsPerson:           "Comprado como particular",
		HoldAsBusiness:         func(company string) string { return "Comprado como empresa: " + company },
		HoldSellerDetails:      "Dados do vendedor",
		HoldSellerUnread:       "Os dados do vendedor não foram lidos.",
		HoldTermsAccept: func(shop string) string {
			return "Ao aprovar, encomenda e aceita as condições de venda de " + shop + "."
		},
		HoldWithdrawConsumer: "Pode exercer o direito de livre resolução nos 14 dias seguintes à entrega.",
		HoldShopGivesDays:    func(shop, days string) string { return shop + " dá " + days + "." },
		HoldWithdrawBusiness: func(company, shop, days string) string {
			return "Comprado para " + company + ": sem direito legal de livre resolução. Devoluções próprias de " + shop + ": " + days + "."
		},
		HoldWithdrawBusinessNone: func(company string) string {
			return "Comprado para " + company + ": sem direito legal de livre resolução, e a loja não aceita devoluções."
		},
		HoldWithdrawBusinessOnly: func(company string) string {
			return "Comprado para " + company + ": sem direito legal de livre resolução."
		},
		HoldWithdrawUnknown: func(shop, days string) string {
			return "Devoluções e livre resolução: condições de " + shop + " (" + days + ")."
		},
		HoldWithdrawUnknownTerms: func(shop string) string { return "Devoluções e livre resolução: condições de " + shop + "." },
		HoldDays: func(n int64) string {
			if n == 1 {
				return "1 dia"
			}
			return pt.Count(n) + " dias"
		},
	}
}
