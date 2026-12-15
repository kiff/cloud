# Brazil access records: the words for both privacy policies (draft)

Not served. These lines go into `/privacy` and `/tafs/privacy`, in every language, in the same deploy that turns the
access-records writers on (kiff/work design/2026-12-15-brazil-access-records.md, "Words"), never ahead of it. The
Brazil section (`country/br.en.md`, `country/br.pt.md`) says the same at more length.

**What we collect, after the request-logs line:**

> **Requests from Brazil.** For each signed-in request that reaches us from Brazil, we also keep its date and time,
> its IP address and source port, and the account it was for, for 6 months, as Brazil's Marco Civil da Internet
> (Art. 15) requires. Only a few people can open these records, and only to answer a court order or another request
> Brazilian law allows.

**Legal bases, a row:**

> | Access records for requests from Brazil | To keep the records Brazilian law requires of us | Legitimate interests (GDPR Art. 6(1)(f)): complying with Brazilian law. Art. 6(1)(c) covers only EU or Member State law. |

**How long we keep it, a row:**

> | Access records for requests from Brazil | 6 months (184 days, so that no 6-month period falls short), then deleted |

Notes for the build:
- "Signed-in": the record is written after the session or token check, at each authenticated edge, never for a
  server-to-server call (the design's writers).
- "From Brazil": as the edge sees the IP. The VPN limit is said in the Brazil section, not here.
- The 184 days plus DynamoDB's TTL lag of up to 2 days is inside "6 months, then deleted" only if the build's
  read-back shows the lag; if it's longer, the line says "about 6 months".
- No Terms line (the design's [verify] stands: the Terms promise nothing about logs).
- The DB-IP Lite attribution (CC BY 4.0), on /subprocessors' or the legal pages' credits:
  "IP country data by DB-IP (db-ip.com), licensed under CC BY 4.0."
