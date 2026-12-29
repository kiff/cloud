package words

import "strconv"

// Spanish Card lines (tú). The call is feminine, as in its other lines.
func init() {
	es.Cards = Cards{
		Money: MoneyStyle{Thousands: ".", CurrencyAfter: true, CurrencyGap: "\u00a0"}, NoCurrency: "(sin moneda)",

		UpToEach:    func(amount string) string { return "hasta " + amount + " por llamada" },
		AtMost:      func(total string) string { return "o sea, como máximo " + total },
		PhoneNotice: "Quienes llamen deben saber que una IA atiende esta línea, quién eres y cómo contactarte, para qué se atienden sus llamadas, cómo se guardan y qué derechos tienen. Al aprobar, confirmas que publicarás ese aviso antes de dar el número.",
		PhoneClaim: func(number, credits string) string {
			return number + ": " + credits + " créditos al mes, hasta que lo devuelvas. Tu sí reserva este número, una vez: la cantidad del primer mes queda retenida y solo se cobra cuando sea tuyo."
		},
		PhoneRelease: func(number string) string {
			return "Devolver " + number + " te pregunta cada vez y no se puede deshacer."
		},
		PhoneClaimName:    "Obtener un número de teléfono",
		Suggested:         func(term string) string { return "Sugerencia de Coach: " + term },
		Needed:            func(term string) string { return "Necesario para lo que pediste: " + term },
		FromWords:         func(quote, term string) string { return "Tus palabras " + quote + ": " + term },
		PhoneReleaseName:  "Devolver un número de teléfono",
		LabelSep:          ": ",
		ListSep:           ", ",
		MoreAsksFirst:     "; para más, te pregunta antes",
		ThenAsks:          ", después te pregunta",
		MoreRefused:       "; por encima, se rechaza",
		ThenRefused:       ", después las llamadas se rechazan",
		EachCallAsks:      "Cada llamada te pregunta antes",
		AccessCallAsks:    "Una llamada que daría acceso a alguien te pregunta antes",
		AccessCallRefused: "Una llamada que daría acceso a alguien se rechaza",
		EachCallRefused:   "Cada llamada se rechaza",
		NoAnswerMinutes: func(n int64) string {
			if n == 1 {
				return "Si no respondes en 1 minuto, no se hace nada."
			}
			return "Si no respondes en " + es.Count(n) + " minutos, no se hace nada."
		},
		NoAnswerHours: func(n int64) string {
			if n == 1 {
				return "Si no respondes en 1 hora, no se hace nada."
			}
			return "Si no respondes en " + es.Count(n) + " horas, no se hace nada."
		},
		NoAnswerDays: func(n int64) string {
			if n == 1 {
				return "Si no respondes en 1 día, no se hace nada."
			}
			return "Si no respondes en " + es.Count(n) + " días, no se hace nada."
		},
		GroupGoesAhead:       "sigue sin preguntar",
		GroupAsksFirst:       "te pregunta primero",
		GroupHandsToYou:      "te lo pasa a ti",
		GroupCant:            "no puede",
		CatRead:              "Leer o navegar, páginas de resultados incluidas",
		CatSearch:            "Buscar en el cuadro del sitio, o filtrar",
		CatChange:            "Cambiar algo",
		CatSend:              "Enviar o publicar",
		CatIdentity:          "Inicio de sesión o identidad",
		CatDataOut:           "Datos que salen",
		CatMoney:             "Dinero",
		LineUnclearAsks:      "Si no sabe qué haría un paso, te pregunta primero.",
		LineUnclearCant:      "Si no sabe qué haría un paso, no lo hace.",
		LineClosedCant:       "No puede enviar, cambiar ni compartir nada más.",
		LineClosedCantAll:    "No puede enviar, cambiar ni compartir nada.",
		KindYouSaidUndoable:  func(tool string) string { return "Dijiste que «" + tool + "» se puede deshacer." },
		KindYouSaidOnlyReads: func(tool string) string { return "Dijiste que «" + tool + "» solo lee." },
		KindYouSaidNoDelete:  func(tool string) string { return "Dijiste que «" + tool + "» solo cambia, no borra." },
		KindRunsOnItsOwn:     "Lo hace por su cuenta, para esta tarea.",
		KindAsksEachTime:     "Te pregunta cada vez.",
		CoachOwnToolsTitle:   "Las herramientas de Coach",
		CoachOwnToolsLine:    "Las herramientas que KIFF lista para Coach, ahora y a medida que crezca la lista, y solo de estos tipos: leer (tus tafs, sus ejecuciones, los planes a la venta, páginas web públicas y la pantalla de esta app mientras Coach la maneja por ti); preparar (cambios en un taf, etiquetas, misiones y notas sobre tu negocio guardadas en tu cuenta); probar una versión sin enviar nada; y pausar o detener un taf, lo que se te pregunta cada vez. Con ellas, Coach nunca envía, paga ni elimina nada, nunca comparte tus datos fuera de tu cuenta ni pone una versión en marcha.",
		CoachToolAdded: func(tool string) string {
			return "KIFF añadió «" + tool + "» a las herramientas de Coach, de los tipos que firmaste, sin una nueva firma. Nada más cambió en la Card."
		},
		CallCount: func(n int64) string {
			if n == 1 {
				return "1 llamada"
			}
			return es.Count(n) + " llamadas"
		},
		WindowAmount: map[string]string{"calendar_day": "en total al día", "rolling_24h": "en cualquier periodo de 24 horas",
			"rolling_1h": "en cualquier periodo de una hora", "rolling_7d": "en cualquier periodo de 7 días", "lifetime": "en total"},
		WindowCount: map[string]string{"calendar_day": "al día", "rolling_24h": "en cualquier periodo de 24 horas",
			"rolling_1h": "en cualquier periodo de una hora", "rolling_7d": "en cualquier periodo de 7 días", "lifetime": "en total"},
		ForEach: func(item string) string { return "por cada " + item },

		Ordinal: func(n int64) string { return strconv.FormatInt(n, 10) + ".ª" },
		WouldBe: func(limit, ordinal string) string { return limit + ": esta sería la " + ordinal },
		WouldBeFor: func(limit, ordinal, value string) string {
			return limit + ": esta sería la " + ordinal + " para " + value
		},
		OverCalls: func(limit int64, ordinal string) string {
			return "Por encima de su límite de " + es.Count(limit) + " llamadas: esta sería la " + ordinal
		},
		KiffStopAsks:    "Si algún día se ejecuta mucho más de lo habitual, KIFF te pregunta antes.",
		KiffStopRefused: "Si algún día se ejecuta mucho más de lo habitual, KIFF lo detiene.",
		OverSafetyCeiling: func(limit int64, ordinal string) string {
			return "Por encima del tope de seguridad de KIFF (" + es.Count(limit) + " llamadas al día): esta sería la " + ordinal
		},
		OverForOneCall:  func(amount, limit string) string { return amount + " supera el límite de " + limit + " por llamada" },
		OverTheTotal:    func(amount, limit string) string { return amount + " superaría el total de " + limit },
		OutsideCard:     "Fuera de la Card",
		OverActionLimit: "Por encima del límite de la Card para una acción",
		OverCardTotal:   "Por encima del total de la Card",
		NotCardResource: "No es uno de los recursos de la Card",

		PendingCalls: func(calls int) string {
			if calls == 1 {
				return "1 de ellas es una llamada que la herramienta rechazó. Cuenta hasta que KIFF pueda confirmar que no pasó nada."
			}
			return es.Count(int64(calls)) + " de ellas son llamadas que la herramienta rechazó. Cuentan hasta que KIFF pueda confirmar que no pasó nada."
		},
		PendingNoUnit: func(calls int) string {
			return "Una parte viene de " + esRefused(calls) + ". Cuenta hasta que KIFF pueda confirmar que no se movió nada."
		},
		PendingAmount: func(amount string, calls int) string {
			return amount + " de ello viene de " + esRefused(calls) + ". Cuenta hasta que KIFF pueda confirmar que no se movió nada."
		},

		CardOf:                func(label string) string { return "Card de " + label },
		TafCard:               "La Card del taf",
		OpensMoney:            "Puede mover dinero",
		OpensDelete:           "Puede eliminar",
		OpensIrreversible:     "Puede hacer lo que no se puede deshacer",
		OnlyWhen:              func(arg, value string) string { return "solo si " + arg + " es " + value + "" },
		OnlyTo:                func(list string) string { return "solo a: " + list },
		OnlyOneOf:             func(arg, list string) string { return "solo si " + arg + " es uno de estos: " + list },
		BuysAsks:              "Compras: te pregunta cada vez",
		BuysWithin:            "Compra dentro de estos límites sin preguntarte",
		PerPurchase:           func(amount string) string { return "hasta " + amount + " por compra" },
		PerDayBuys:            func(amount string) string { return "hasta " + amount + " al día" },
		PerWeekBuys:           func(amount string) string { return "hasta " + amount + " en cualquier periodo de 7 días" },
		PerMonthBuys:          func(amount string) string { return "hasta " + amount + " en cualquier periodo de 30 días" },
		FillsInToBuy:          "para comprar, rellena y hace clic en las páginas de la tienda por sí solo, pero si un formulario pide tus datos, te pregunta",
		BuysAloneUpTo:         func(amount string) string { return "Compra hasta " + amount + " por compra sin preguntarte" },
		PurchasePastAsks:      "por encima de cualquiera de estos límites, te pregunta cada vez",
		PurchaseNewShop:       "la primera vez en una tienda donde no has comprado, te pregunta",
		PurchaseOwnStop:       "por encima del límite de seguridad propio de KIFF para el día, te pregunta",
		PurchaseOverRefusedAt: func(amount string) string { return "una compra de más de " + amount + " se rechaza" },
		PurchasesADay: func(n int64) string {
			if n == 1 {
				return "1 compra al día"
			}
			return "" + es.Count(n) + " compras al día"
		},
		PurchasesAnHour: func(n int64) string {
			if n == 1 {
				return "1 compra en cualquier periodo de una hora"
			}
			return "" + es.Count(n) + " compras en cualquier periodo de una hora"
		},
		AtShops:        func(list string) string { return "solo estos tipos de comercio: " + list + "" },
		DeliversOnlyTo: func(address string) string { return "solo entrega en: " + address },
		BuysOnlyAtOne: func(shop string) string {
			return "pregunta antes de comprar en cualquier sitio que no sea " + shop + " o una de sus propias direcciones"
		},
		BuysOnlyAtSeveral: func(list string) string {
			return "pregunta antes de comprar en cualquier sitio que no sea " + list + " o una dirección propia de alguna de ellas"
		},
		OrdersFor:       func(who string) string { return "pide a nombre de: " + who },
		InvoicesTo:      func(who string) string { return "facturas a nombre de: " + who },
		TypedNotChecked: "los datos del comprador y de la factura se escriben al pagar, sin comprobarlos en la página de la tienda",
		PriceUpTo: func(amount, reasons string) string {
			return "puede costar hasta " + amount + " más de lo mostrado, por " + reasons + ""
		},
		ShopKinds:           map[string]string{"stationery_stores_office_and_school_supply_stores": "papelerías", "stationary_office_supplies_printing_and_writing_paper": "tiendas de material de oficina y papel", "book_stores": "librerías", "electronics_stores": "tiendas de electrónica", "grocery_stores_supermarkets": "tiendas de alimentación y supermercados"},
		PurchaseOverRefused: "una compra que supera un límite se rechaza",
		PriceReasons:        map[string]string{"shipping": "el envío", "tax": "los impuestos"},
		PaysOnly:            func(list string) string { return "paga solo de estas formas, en este orden: " + list },
		PayWays:             map[string]string{"shop_system": "una tarjeta creada solo para este pedido, a través del propio sistema de la tienda", "card_on_page": "una tarjeta creada solo para este pedido, en la página de la tienda", "chrome_ready": "listo en tu Chrome, y pagas con tu propia tarjeta", "shop_page": "la página de la tienda, abierta para que pagues tú"},
	}
}

func esRefused(n int) string {
	if n == 1 {
		return "1 llamada que la herramienta rechazó"
	}
	return es.Count(int64(n)) + " llamadas que la herramienta rechazó"
}
