package geoip

import (
	"sort"
	"strings"
)

// CountryInfo describes an ISO 3166-1 alpha-2 country for UI selection.
type CountryInfo struct {
	Code    string `json:"code"`
	NameRU  string `json:"nameRu"`
	NameEN  string `json:"nameEn"`
	Popular bool   `json:"popular"`
}

var popularCountryCodes = map[string]bool{
	"RU": true, "KZ": true, "BY": true, "UZ": true, "UA": true,
	"KG": true, "AM": true, "GE": true, "AZ": true, "TJ": true,
	"TM": true, "MD": true, "DE": true, "NL": true, "PL": true,
	"FI": true, "SE": true, "FR": true, "GB": true, "TR": true,
	"US": true, "CA": true, "JP": true, "KR": true, "SG": true,
}

var allCountriesCatalog = []CountryInfo{
	{Code: "AD", NameRU: "Андорра", NameEN: "Andorra"},
	{Code: "AE", NameRU: "ОАЭ", NameEN: "United Arab Emirates"},
	{Code: "AF", NameRU: "Афганистан", NameEN: "Afghanistan"},
	{Code: "AG", NameRU: "Антигуа и Барбуда", NameEN: "Antigua and Barbuda"},
	{Code: "AI", NameRU: "Ангилья", NameEN: "Anguilla"},
	{Code: "AL", NameRU: "Албания", NameEN: "Albania"},
	{Code: "AM", NameRU: "Армения", NameEN: "Armenia"},
	{Code: "AO", NameRU: "Ангола", NameEN: "Angola"},
	{Code: "AQ", NameRU: "Антарктида", NameEN: "Antarctica"},
	{Code: "AR", NameRU: "Аргентина", NameEN: "Argentina"},
	{Code: "AS", NameRU: "Американское Самоа", NameEN: "American Samoa"},
	{Code: "AT", NameRU: "Австрия", NameEN: "Austria"},
	{Code: "AU", NameRU: "Австралия", NameEN: "Australia"},
	{Code: "AW", NameRU: "Аруба", NameEN: "Aruba"},
	{Code: "AX", NameRU: "Аландские острова", NameEN: "Aland Islands"},
	{Code: "AZ", NameRU: "Азербайджан", NameEN: "Azerbaijan"},
	{Code: "BA", NameRU: "Босния и Герцеговина", NameEN: "Bosnia and Herzegovina"},
	{Code: "BB", NameRU: "Барбадос", NameEN: "Barbados"},
	{Code: "BD", NameRU: "Бангладеш", NameEN: "Bangladesh"},
	{Code: "BE", NameRU: "Бельгия", NameEN: "Belgium"},
	{Code: "BF", NameRU: "Буркина-Фасо", NameEN: "Burkina Faso"},
	{Code: "BG", NameRU: "Болгария", NameEN: "Bulgaria"},
	{Code: "BH", NameRU: "Бахрейн", NameEN: "Bahrain"},
	{Code: "BI", NameRU: "Бурунди", NameEN: "Burundi"},
	{Code: "BJ", NameRU: "Бенин", NameEN: "Benin"},
	{Code: "BL", NameRU: "Сен-Бартелеми", NameEN: "Saint Barthelemy"},
	{Code: "BM", NameRU: "Бермуды", NameEN: "Bermuda"},
	{Code: "BN", NameRU: "Бруней", NameEN: "Brunei"},
	{Code: "BO", NameRU: "Боливия", NameEN: "Bolivia"},
	{Code: "BQ", NameRU: "Бонэйр, Синт-Эстатиус и Саба", NameEN: "Caribbean Netherlands"},
	{Code: "BR", NameRU: "Бразилия", NameEN: "Brazil"},
	{Code: "BS", NameRU: "Багамы", NameEN: "Bahamas"},
	{Code: "BT", NameRU: "Бутан", NameEN: "Bhutan"},
	{Code: "BV", NameRU: "Остров Буве", NameEN: "Bouvet Island"},
	{Code: "BW", NameRU: "Ботсвана", NameEN: "Botswana"},
	{Code: "BY", NameRU: "Беларусь", NameEN: "Belarus"},
	{Code: "BZ", NameRU: "Белиз", NameEN: "Belize"},
	{Code: "CA", NameRU: "Канада", NameEN: "Canada"},
	{Code: "CC", NameRU: "Кокосовые острова", NameEN: "Cocos Islands"},
	{Code: "CD", NameRU: "ДР Конго", NameEN: "DR Congo"},
	{Code: "CF", NameRU: "ЦАР", NameEN: "Central African Republic"},
	{Code: "CG", NameRU: "Республика Конго", NameEN: "Republic of the Congo"},
	{Code: "CH", NameRU: "Швейцария", NameEN: "Switzerland"},
	{Code: "CI", NameRU: "Кот-д'Ивуар", NameEN: "Cote d'Ivoire"},
	{Code: "CK", NameRU: "Острова Кука", NameEN: "Cook Islands"},
	{Code: "CL", NameRU: "Чили", NameEN: "Chile"},
	{Code: "CM", NameRU: "Камерун", NameEN: "Cameroon"},
	{Code: "CN", NameRU: "Китай", NameEN: "China"},
	{Code: "CO", NameRU: "Колумбия", NameEN: "Colombia"},
	{Code: "CR", NameRU: "Коста-Рика", NameEN: "Costa Rica"},
	{Code: "CU", NameRU: "Куба", NameEN: "Cuba"},
	{Code: "CV", NameRU: "Кабо-Верде", NameEN: "Cabo Verde"},
	{Code: "CW", NameRU: "Кюрасао", NameEN: "Curacao"},
	{Code: "CX", NameRU: "Остров Рождества", NameEN: "Christmas Island"},
	{Code: "CY", NameRU: "Кипр", NameEN: "Cyprus"},
	{Code: "CZ", NameRU: "Чехия", NameEN: "Czechia"},
	{Code: "DE", NameRU: "Германия", NameEN: "Germany"},
	{Code: "DJ", NameRU: "Джибути", NameEN: "Djibouti"},
	{Code: "DK", NameRU: "Дания", NameEN: "Denmark"},
	{Code: "DM", NameRU: "Доминика", NameEN: "Dominica"},
	{Code: "DO", NameRU: "Доминиканская Республика", NameEN: "Dominican Republic"},
	{Code: "DZ", NameRU: "Алжир", NameEN: "Algeria"},
	{Code: "EC", NameRU: "Эквадор", NameEN: "Ecuador"},
	{Code: "EE", NameRU: "Эстония", NameEN: "Estonia"},
	{Code: "EG", NameRU: "Египет", NameEN: "Egypt"},
	{Code: "EH", NameRU: "Западная Сахара", NameEN: "Western Sahara"},
	{Code: "ER", NameRU: "Эритрея", NameEN: "Eritrea"},
	{Code: "ES", NameRU: "Испания", NameEN: "Spain"},
	{Code: "ET", NameRU: "Эфиопия", NameEN: "Ethiopia"},
	{Code: "FI", NameRU: "Финляндия", NameEN: "Finland"},
	{Code: "FJ", NameRU: "Фиджи", NameEN: "Fiji"},
	{Code: "FK", NameRU: "Фолклендские острова", NameEN: "Falkland Islands"},
	{Code: "FM", NameRU: "Микронезия", NameEN: "Micronesia"},
	{Code: "FO", NameRU: "Фарерские острова", NameEN: "Faroe Islands"},
	{Code: "FR", NameRU: "Франция", NameEN: "France"},
	{Code: "GA", NameRU: "Габон", NameEN: "Gabon"},
	{Code: "GB", NameRU: "Великобритания", NameEN: "United Kingdom"},
	{Code: "GD", NameRU: "Гренада", NameEN: "Grenada"},
	{Code: "GE", NameRU: "Грузия", NameEN: "Georgia"},
	{Code: "GF", NameRU: "Французская Гвиана", NameEN: "French Guiana"},
	{Code: "GG", NameRU: "Гернси", NameEN: "Guernsey"},
	{Code: "GH", NameRU: "Гана", NameEN: "Ghana"},
	{Code: "GI", NameRU: "Гибралтар", NameEN: "Gibraltar"},
	{Code: "GL", NameRU: "Гренландия", NameEN: "Greenland"},
	{Code: "GM", NameRU: "Гамбия", NameEN: "Gambia"},
	{Code: "GN", NameRU: "Гвинея", NameEN: "Guinea"},
	{Code: "GP", NameRU: "Гваделупа", NameEN: "Guadeloupe"},
	{Code: "GQ", NameRU: "Экваториальная Гвинея", NameEN: "Equatorial Guinea"},
	{Code: "GR", NameRU: "Греция", NameEN: "Greece"},
	{Code: "GS", NameRU: "Южная Георгия и Южные Сандвичевы острова", NameEN: "South Georgia"},
	{Code: "GT", NameRU: "Гватемала", NameEN: "Guatemala"},
	{Code: "GU", NameRU: "Гуам", NameEN: "Guam"},
	{Code: "GW", NameRU: "Гвинея-Бисау", NameEN: "Guinea-Bissau"},
	{Code: "GY", NameRU: "Гайана", NameEN: "Guyana"},
	{Code: "HK", NameRU: "Гонконг", NameEN: "Hong Kong"},
	{Code: "HM", NameRU: "Херд и Макдональд", NameEN: "Heard Island and McDonald Islands"},
	{Code: "HN", NameRU: "Гондурас", NameEN: "Honduras"},
	{Code: "HR", NameRU: "Хорватия", NameEN: "Croatia"},
	{Code: "HT", NameRU: "Гаити", NameEN: "Haiti"},
	{Code: "HU", NameRU: "Венгрия", NameEN: "Hungary"},
	{Code: "ID", NameRU: "Индонезия", NameEN: "Indonesia"},
	{Code: "IE", NameRU: "Ирландия", NameEN: "Ireland"},
	{Code: "IL", NameRU: "Израиль", NameEN: "Israel"},
	{Code: "IM", NameRU: "Остров Мэн", NameEN: "Isle of Man"},
	{Code: "IN", NameRU: "Индия", NameEN: "India"},
	{Code: "IO", NameRU: "Британская территория в Индийском океане", NameEN: "British Indian Ocean Territory"},
	{Code: "IQ", NameRU: "Ирак", NameEN: "Iraq"},
	{Code: "IR", NameRU: "Иран", NameEN: "Iran"},
	{Code: "IS", NameRU: "Исландия", NameEN: "Iceland"},
	{Code: "IT", NameRU: "Италия", NameEN: "Italy"},
	{Code: "JE", NameRU: "Джерси", NameEN: "Jersey"},
	{Code: "JM", NameRU: "Ямайка", NameEN: "Jamaica"},
	{Code: "JO", NameRU: "Иордания", NameEN: "Jordan"},
	{Code: "JP", NameRU: "Япония", NameEN: "Japan"},
	{Code: "KE", NameRU: "Кения", NameEN: "Kenya"},
	{Code: "KG", NameRU: "Кыргызстан", NameEN: "Kyrgyzstan"},
	{Code: "KH", NameRU: "Камбоджа", NameEN: "Cambodia"},
	{Code: "KI", NameRU: "Кирибати", NameEN: "Kiribati"},
	{Code: "KM", NameRU: "Коморы", NameEN: "Comoros"},
	{Code: "KN", NameRU: "Сент-Китс и Невис", NameEN: "Saint Kitts and Nevis"},
	{Code: "KP", NameRU: "КНДР", NameEN: "North Korea"},
	{Code: "KR", NameRU: "Южная Корея", NameEN: "South Korea"},
	{Code: "KW", NameRU: "Кувейт", NameEN: "Kuwait"},
	{Code: "KY", NameRU: "Каймановы острова", NameEN: "Cayman Islands"},
	{Code: "KZ", NameRU: "Казахстан", NameEN: "Kazakhstan"},
	{Code: "LA", NameRU: "Лаос", NameEN: "Laos"},
	{Code: "LB", NameRU: "Ливан", NameEN: "Lebanon"},
	{Code: "LC", NameRU: "Сент-Люсия", NameEN: "Saint Lucia"},
	{Code: "LI", NameRU: "Лихтенштейн", NameEN: "Liechtenstein"},
	{Code: "LK", NameRU: "Шри-Ланка", NameEN: "Sri Lanka"},
	{Code: "LR", NameRU: "Либерия", NameEN: "Liberia"},
	{Code: "LS", NameRU: "Лесото", NameEN: "Lesotho"},
	{Code: "LT", NameRU: "Литва", NameEN: "Lithuania"},
	{Code: "LU", NameRU: "Люксембург", NameEN: "Luxembourg"},
	{Code: "LV", NameRU: "Латвия", NameEN: "Latvia"},
	{Code: "LY", NameRU: "Ливия", NameEN: "Libya"},
	{Code: "MA", NameRU: "Марокко", NameEN: "Morocco"},
	{Code: "MC", NameRU: "Монако", NameEN: "Monaco"},
	{Code: "MD", NameRU: "Молдова", NameEN: "Moldova"},
	{Code: "ME", NameRU: "Черногория", NameEN: "Montenegro"},
	{Code: "MF", NameRU: "Сен-Мартен", NameEN: "Saint Martin"},
	{Code: "MG", NameRU: "Мадагаскар", NameEN: "Madagascar"},
	{Code: "MH", NameRU: "Маршалловы Острова", NameEN: "Marshall Islands"},
	{Code: "MK", NameRU: "Северная Македония", NameEN: "North Macedonia"},
	{Code: "ML", NameRU: "Мали", NameEN: "Mali"},
	{Code: "MM", NameRU: "Мьянма", NameEN: "Myanmar"},
	{Code: "MN", NameRU: "Монголия", NameEN: "Mongolia"},
	{Code: "MO", NameRU: "Макао", NameEN: "Macau"},
	{Code: "MP", NameRU: "Северные Марианские острова", NameEN: "Northern Mariana Islands"},
	{Code: "MQ", NameRU: "Мартиника", NameEN: "Martinique"},
	{Code: "MR", NameRU: "Мавритания", NameEN: "Mauritania"},
	{Code: "MS", NameRU: "Монтсеррат", NameEN: "Montserrat"},
	{Code: "MT", NameRU: "Мальта", NameEN: "Malta"},
	{Code: "MU", NameRU: "Маврикий", NameEN: "Mauritius"},
	{Code: "MV", NameRU: "Мальдивы", NameEN: "Maldives"},
	{Code: "MW", NameRU: "Малави", NameEN: "Malawi"},
	{Code: "MX", NameRU: "Мексика", NameEN: "Mexico"},
	{Code: "MY", NameRU: "Малайзия", NameEN: "Malaysia"},
	{Code: "MZ", NameRU: "Мозамбик", NameEN: "Mozambique"},
	{Code: "NA", NameRU: "Намибия", NameEN: "Namibia"},
	{Code: "NC", NameRU: "Новая Каледония", NameEN: "New Caledonia"},
	{Code: "NE", NameRU: "Нигер", NameEN: "Niger"},
	{Code: "NF", NameRU: "Остров Норфолк", NameEN: "Norfolk Island"},
	{Code: "NG", NameRU: "Нигерия", NameEN: "Nigeria"},
	{Code: "NI", NameRU: "Никарагуа", NameEN: "Nicaragua"},
	{Code: "NL", NameRU: "Нидерланды", NameEN: "Netherlands"},
	{Code: "NO", NameRU: "Норвегия", NameEN: "Norway"},
	{Code: "NP", NameRU: "Непал", NameEN: "Nepal"},
	{Code: "NR", NameRU: "Науру", NameEN: "Nauru"},
	{Code: "NU", NameRU: "Ниуэ", NameEN: "Niue"},
	{Code: "NZ", NameRU: "Новая Зеландия", NameEN: "New Zealand"},
	{Code: "OM", NameRU: "Оман", NameEN: "Oman"},
	{Code: "PA", NameRU: "Панама", NameEN: "Panama"},
	{Code: "PE", NameRU: "Перу", NameEN: "Peru"},
	{Code: "PF", NameRU: "Французская Полинезия", NameEN: "French Polynesia"},
	{Code: "PG", NameRU: "Папуа — Новая Гвинея", NameEN: "Papua New Guinea"},
	{Code: "PH", NameRU: "Филиппины", NameEN: "Philippines"},
	{Code: "PK", NameRU: "Пакистан", NameEN: "Pakistan"},
	{Code: "PL", NameRU: "Польша", NameEN: "Poland"},
	{Code: "PM", NameRU: "Сен-Пьер и Микелон", NameEN: "Saint Pierre and Miquelon"},
	{Code: "PN", NameRU: "Питкэрн", NameEN: "Pitcairn"},
	{Code: "PR", NameRU: "Пуэрто-Рико", NameEN: "Puerto Rico"},
	{Code: "PS", NameRU: "Палестина", NameEN: "Palestine"},
	{Code: "PT", NameRU: "Португалия", NameEN: "Portugal"},
	{Code: "PW", NameRU: "Палау", NameEN: "Palau"},
	{Code: "PY", NameRU: "Парагвай", NameEN: "Paraguay"},
	{Code: "QA", NameRU: "Катар", NameEN: "Qatar"},
	{Code: "RE", NameRU: "Реюньон", NameEN: "Reunion"},
	{Code: "RO", NameRU: "Румыния", NameEN: "Romania"},
	{Code: "RS", NameRU: "Сербия", NameEN: "Serbia"},
	{Code: "RU", NameRU: "Россия", NameEN: "Russia"},
	{Code: "RW", NameRU: "Руанда", NameEN: "Rwanda"},
	{Code: "SA", NameRU: "Саудовская Аравия", NameEN: "Saudi Arabia"},
	{Code: "SB", NameRU: "Соломоновы Острова", NameEN: "Solomon Islands"},
	{Code: "SC", NameRU: "Сейшелы", NameEN: "Seychelles"},
	{Code: "SD", NameRU: "Судан", NameEN: "Sudan"},
	{Code: "SE", NameRU: "Швеция", NameEN: "Sweden"},
	{Code: "SG", NameRU: "Сингапур", NameEN: "Singapore"},
	{Code: "SH", NameRU: "Острова Святой Елены, Вознесения и Тристан-да-Кунья", NameEN: "Saint Helena"},
	{Code: "SI", NameRU: "Словения", NameEN: "Slovenia"},
	{Code: "SJ", NameRU: "Шпицберген и Ян-Майен", NameEN: "Svalbard and Jan Mayen"},
	{Code: "SK", NameRU: "Словакия", NameEN: "Slovakia"},
	{Code: "SL", NameRU: "Сьерра-Леоне", NameEN: "Sierra Leone"},
	{Code: "SM", NameRU: "Сан-Марино", NameEN: "San Marino"},
	{Code: "SN", NameRU: "Сенегал", NameEN: "Senegal"},
	{Code: "SO", NameRU: "Сомали", NameEN: "Somalia"},
	{Code: "SR", NameRU: "Суринам", NameEN: "Suriname"},
	{Code: "SS", NameRU: "Южный Судан", NameEN: "South Sudan"},
	{Code: "ST", NameRU: "Сан-Томе и Принсипи", NameEN: "Sao Tome and Principe"},
	{Code: "SV", NameRU: "Сальвадор", NameEN: "El Salvador"},
	{Code: "SX", NameRU: "Синт-Мартен", NameEN: "Sint Maarten"},
	{Code: "SY", NameRU: "Сирия", NameEN: "Syria"},
	{Code: "SZ", NameRU: "Эсватини", NameEN: "Eswatini"},
	{Code: "TC", NameRU: "Теркс и Кайкос", NameEN: "Turks and Caicos Islands"},
	{Code: "TD", NameRU: "Чад", NameEN: "Chad"},
	{Code: "TF", NameRU: "Французские Южные и Антарктические территории", NameEN: "French Southern Territories"},
	{Code: "TG", NameRU: "Того", NameEN: "Togo"},
	{Code: "TH", NameRU: "Таиланд", NameEN: "Thailand"},
	{Code: "TJ", NameRU: "Таджикистан", NameEN: "Tajikistan"},
	{Code: "TK", NameRU: "Токелау", NameEN: "Tokelau"},
	{Code: "TL", NameRU: "Восточный Тимор", NameEN: "Timor-Leste"},
	{Code: "TM", NameRU: "Туркменистан", NameEN: "Turkmenistan"},
	{Code: "TN", NameRU: "Тунис", NameEN: "Tunisia"},
	{Code: "TO", NameRU: "Тонга", NameEN: "Tonga"},
	{Code: "TR", NameRU: "Турция", NameEN: "Turkey"},
	{Code: "TT", NameRU: "Тринидад и Тобаго", NameEN: "Trinidad and Tobago"},
	{Code: "TV", NameRU: "Тувалу", NameEN: "Tuvalu"},
	{Code: "TW", NameRU: "Тайвань", NameEN: "Taiwan"},
	{Code: "TZ", NameRU: "Танзания", NameEN: "Tanzania"},
	{Code: "UA", NameRU: "Украина", NameEN: "Ukraine"},
	{Code: "UG", NameRU: "Уганда", NameEN: "Uganda"},
	{Code: "UM", NameRU: "Внешние малые острова США", NameEN: "US Minor Outlying Islands"},
	{Code: "US", NameRU: "США", NameEN: "United States"},
	{Code: "UY", NameRU: "Уругвай", NameEN: "Uruguay"},
	{Code: "UZ", NameRU: "Узбекистан", NameEN: "Uzbekistan"},
	{Code: "VA", NameRU: "Ватикан", NameEN: "Vatican City"},
	{Code: "VC", NameRU: "Сент-Винсент и Гренадины", NameEN: "Saint Vincent and the Grenadines"},
	{Code: "VE", NameRU: "Венесуэла", NameEN: "Venezuela"},
	{Code: "VG", NameRU: "Британские Виргинские острова", NameEN: "British Virgin Islands"},
	{Code: "VI", NameRU: "Американские Виргинские острова", NameEN: "US Virgin Islands"},
	{Code: "VN", NameRU: "Вьетнам", NameEN: "Vietnam"},
	{Code: "VU", NameRU: "Вануату", NameEN: "Vanuatu"},
	{Code: "WF", NameRU: "Уоллис и Футуна", NameEN: "Wallis and Futuna"},
	{Code: "WS", NameRU: "Самоа", NameEN: "Samoa"},
	{Code: "XK", NameRU: "Косово", NameEN: "Kosovo"},
	{Code: "YE", NameRU: "Йемен", NameEN: "Yemen"},
	{Code: "YT", NameRU: "Майотта", NameEN: "Mayotte"},
	{Code: "ZA", NameRU: "ЮАР", NameEN: "South Africa"},
	{Code: "ZM", NameRU: "Замбия", NameEN: "Zambia"},
	{Code: "ZW", NameRU: "Зимбабве", NameEN: "Zimbabwe"},
}

var countryCatalogByCode = func() map[string]CountryInfo {
	m := make(map[string]CountryInfo, len(allCountriesCatalog))
	for _, c := range allCountriesCatalog {
		c.Popular = popularCountryCodes[c.Code]
		m[c.Code] = c
	}
	return m
}()

// NormalizeCountryCodes validates, deduplicates, and sorts ISO 3166-1 alpha-2 codes.
// Always returns a non-nil slice.
func NormalizeCountryCodes(codes []string) []string {
	if len(codes) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(codes))
	out := make([]string, 0, len(codes))
	for _, raw := range codes {
		c := strings.ToUpper(strings.TrimSpace(raw))
		if len(c) != 2 || !isValidCountryCodeBytes(c[0], c[1]) || isSentinelCountryCode(c) {
			continue
		}
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// AvailableCountries returns the country list sorted with Popular countries first,
// then alphabetically by Russian name. If db is non-nil, only countries present in db
// (plus any unknown codes present in db) are included.
func AvailableCountries(db *Database) []CountryInfo {
	out := make([]CountryInfo, 0, len(allCountriesCatalog))
	if db == nil {
		for _, c := range allCountriesCatalog {
			c.Popular = popularCountryCodes[c.Code]
			out = append(out, c)
		}
	} else {
		for _, cc := range db.countries {
			if info, ok := countryCatalogByCode[cc]; ok {
				out = append(out, info)
			} else {
				out = append(out, CountryInfo{
					Code:    cc,
					NameRU:  cc,
					NameEN:  cc,
					Popular: popularCountryCodes[cc],
				})
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Popular != out[j].Popular {
			return out[i].Popular
		}
		return out[i].NameRU < out[j].NameRU
	})
	return out
}
