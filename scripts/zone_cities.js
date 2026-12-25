// Writes api/internal/words/zone_cities.json: each time zone's city as CLDR
// spells it, by language KIFF writes in, only where that isn't the zone's own
// name ("Europe/Kiev" reads Kyiv in English; Paris reads パリ in Japanese).
// Node's ICU doesn't serve these names, so it runs on a Mac, whose does. From
// the repository root, with the languages as arguments:
//   osascript -l JavaScript scripts/zone_cities.js ar az bg ...
ObjC.import("Foundation");

// KIFF's Chinese is the traditional one, and its Serbian is in Latin letters.
const spelled = { zh: "zh-Hant", sr: "sr-Latn" };

function run(langs) {
  const read = $.NSString.stringWithContentsOfFileEncodingError("/usr/share/zoneinfo/zone.tab", 4, null);
  const zones = ObjC.unwrap(read).split("\n").filter((l) => l && l[0] !== "#").map((l) => l.split("\t")[2]);
  const all = [...new Set(zones.concat(ObjC.deepUnwrap($.NSTimeZone.knownTimeZoneNames)))].filter((z) => z.includes("/")).sort();
  const now = $.NSDate.date;
  const format = $.NSDateFormatter.alloc.init;
  const rows = [...new Set(langs)].sort().map((l) => {
    format.locale = $.NSLocale.localeWithLocaleIdentifier(spelled[l] || l);
    format.dateFormat = "VVV";
    const cities = {};
    for (const z of all) {
      const zone = $.NSTimeZone.timeZoneWithName(z);
      if (zone.isNil()) continue;
      format.timeZone = zone;
      // Catalan's list puts an article last ("Caire, el"); a line says it first.
      const city = (ObjC.unwrap(format.stringFromDate(now)) || "").replace(/^(.+), (el|la|els|les)$/, "$2 $1");
      if (city && city !== z.slice(z.lastIndexOf("/") + 1).replace(/_/g, " ")) cities[z] = city;
    }
    return `${JSON.stringify(l)}: ${JSON.stringify(cities)}`;
  });
  $(`{\n${rows.join(",\n")}\n}\n`).writeToFileAtomicallyEncodingError("api/internal/words/zone_cities.json", true, 4, null);
}
