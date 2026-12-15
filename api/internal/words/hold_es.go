package words

import "fmt"

// The held purchase's sheet in this language.
func init() {
	es.PurchaseHold = PurchaseHold{
		HoldBuyFrom:   func(shop string) string { return fmt.Sprintf("Comprar en %s", shop) },
		HoldPrompt:    func(shop, total string) string { return fmt.Sprintf("Comprar en %s · %s", shop, total) },
		HoldTotalNote: "Con envío e IVA, como lo muestra la página de pago",
		HoldShowMore:  "Mostrar más",
		HoldShowLess:  "Mostrar menos",
		HoldGrant: func(max string) string {
			return fmt.Sprintf("Una tarjeta para esta compra: hasta %s, en esta tienda, de un solo uso.", max)
		},
		HoldBuysNow:             "Compra ahora. Si la tienda no la acepta en 15 minutos, no se compra nada.",
		HoldNothingUntil:        "No se compra nada sin que pulses Aprobar.",
		HoldReasonOutsideLimits: "Está fuera de los límites de tu Card.",
		HoldReasonAsksEachTime:  "Tu Card te pregunta cada vez.",
		HoldBoughtFor:           func(shop string) string { return fmt.Sprintf("Vendido por %s, comprado para ti por tafs.", shop) },
		HoldUnderCard:           func(card string) string { return fmt.Sprintf("Con tu Card «%s».", card) },
		HoldStatement:           func(name string) string { return fmt.Sprintf("Tu extracto mostrará «%s».", name) },
		HoldStatementUnknown:    "El nombre que aparecerá en tu extracto aún no se conoce.",
		HoldShipping:            "Envío",
		HoldVATIncluded:         "IVA incluido",
		HoldVATOnTop:            "+ IVA",
		HoldPriceRule: func(amount, reasons string) string {
			return fmt.Sprintf("Puede subir hasta %s más por %s.", amount, reasons)
		},
		HoldAnd:           " y ",
		HoldDeliversTo:    func(address string) string { return fmt.Sprintf("Entrega en: %s", address) },
		HoldShopFormSays:  func(address string) string { return fmt.Sprintf("El formulario de la tienda dice: %s", address) },
		DeliveryElsewhere: "La tienda quiere entregar en una dirección distinta de la que guardaste; no se compró nada.",
		DeliveryUnread:    "tafs no puede confirmar la dirección de entrega en esta página; no se compró nada.",
		DeliveryNoAddress: "Esta Card no tiene dirección de entrega: añade una a la Card.",
		PurchasesNotInCountry: func(country string) string {
			return fmt.Sprintf("Las Cards que compran aún no están disponibles para el país de tu empresa (%s).", country)
		},
		PurchasesNotForAccount: "Las Cards que compran aún no están disponibles para esta cuenta.",
		PurchasesNotSetUp:      "Las Cards que compran aún no están configuradas para esta cuenta.",
	}
}
