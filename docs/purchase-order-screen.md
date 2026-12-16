# The order screen's EU lines

A held purchase's sheet is the order screen the person approves with their fingerprint (`purchase.ApprovalWith`). Where
the taf places the order, it's the only screen the person sees before the order. So it shows what the shop's own order
page would have shown just before the order, as the EU's consumer rules ask. Each line comes from the case alone, and
none comes from the checkout page's words or from the taf.

## Where each fact comes from

- **Who buys** is the Card's (`mandate.PurchaseRule.As`): `person` or `business`, the owner's answer from their buying
  profile, signed with the Card.
  - A business is named by the Card's invoice.
  - A Card with no answer leaves it unknown, and nothing is guessed from a VAT number or a name.
  - A change to it is listed with the invoice's ("Changes what … invoices say"), so the owner signs it.
- **Who sells** is KIFF's row for the shop (`purchase.ShopRows`, `shop_rows.json`), found by the checkout's exact site
  and country. Each row gives:
  - the seller's legal name;
  - the page with its address and contact (`notice`);
  - its terms of sale;
  - its own returns window (`returns_days`: `0` when it takes none, `null` when not read);
  - whether its own terms grant a person 14 days to withdraw (`withdrawal_14`, read from its terms that day; left out:
    not granted, or not read);
  - the day it was read.
  A row ships only after review.
  - **A marketplace's row names no seller.** On a partner's item, the shop isn't the seller. Until the checkout itself
    says who sells, a shop marked `marketplace` gives the case no seller.
- The case carries both, signed (`buyer`, `seller`). A case with neither is one as before them, with the same digest.

## The lines

- **The title and the action** say that it orders and pays ("Order and pay", "Order and pay €84.20"; in German
  "Zahlungspflichtig bestellen").
- **Who buys** (`buyer_as`): "Bought as a person", or "Bought as a business: {company}". It's shown only when the Card
  says.
- **The seller** (`seller_name`, `seller_details`, `seller_details_url`): the legal name and a "Seller details" link,
  from the row. With no row, the line says the seller's details weren't read, and nothing is linked.
- **The terms** (`terms`, `terms_url`): "By approving, you order and accept {shop}'s terms of sale.", linked when the
  row has them.
- **Withdrawal** (`withdrawal`): one line, picked from who buys and the row, never assumed:
  - **a person:** "You can withdraw within 14 days of delivery." only when the row says the shop's own terms grant it
    (`withdrawal_14`). Then "{shop} gives {n} days." only when the shop gives more than 14. With no row, or terms that
    don't say it, a person gets the shop's terms line below: the right doesn't hold outside the EU, nor for items the
    law excludes, so it's never said from the law alone;
  - **a business:** no legal right to withdraw. After that, the shop's own returns ({n} days), "the shop takes no
    returns" (0), or nothing more (not read, or no row);
  - **who buys unknown:** the shop's terms ({n} days), or the shop's terms alone (0, not read, or no row). It claims no
    right either way.
- A count of days is said in the language's plural ("1 day", "1 dzień").

## Not yet

- A line excluded from returns (made to order, a sealed hygiene item once opened) isn't claimed. That waits for a
  checkout line tied to its product page, whose structured return policy can say so. It's never read from a page's
  words.
- A row's `withdrawal_14` says what the shop's terms grant in general. An item its terms exclude still shows the
  person's line until a checkout line can carry that item's exclusion.
