// The app's words in the person's language. English ships in the bundle; the others are signed language packs the server
// installs (GET /api/v1/languages/<code>/pack), loaded when picked. Any missing line, or a pack not installed yet, shows English.
import { to } from '#lib/core/paths.ts';

export type Locale =
	| 'en' | 'es' | 'es-419' | 'pt-br' | 'pt-pt' | 'fr' | 'de' | 'it' | 'nl' | 'sv' | 'nb' | 'da' | 'fi' | 'ru' | 'uk' | 'pl' | 'cs' | 'hu' | 'ro' | 'el'
	| 'sk' | 'bg' | 'sr' | 'hr' | 'bs' | 'sl' | 'ca' | 'eu' | 'lt' | 'lv' | 'et' | 'is'
	| 'zh-cn' | 'zh-tw' | 'ja' | 'ko' | 'hi' | 'bn' | 'ta' | 'te' | 'ml' | 'id' | 'ms' | 'fil' | 'vi' | 'th' | 'tr' | 'he' | 'fa' | 'ar'
	| 'ur' | 'ps' | 'mr' | 'gu' | 'kn' | 'pa' | 'ne' | 'si' | 'my' | 'km' | 'am' | 'sw' | 'zu' | 'af' | 'uz' | 'kk' | 'az' | 'ka' | 'hy' | 'mn' | 'sq' | 'mk' | 'gl' | 'cy' | 'fr-ca'
	| 'be' | 'ga' | 'lb' | 'mt' | 'nn' | 'eo' | 'ku' | 'ky' | 'lo' | 'tg'
	| 'as' | 'ceb' | 'jv' | 'or' | 'su';
export type LocaleChoice = Locale | 'auto';

/** Each language named in itself, in the same order as holyarrs.com. */
export const LOCALES: { code: Locale; name: string }[] = [
	{ code: 'en', name: 'English' },
	{ code: 'es', name: 'Español' },
	{ code: 'es-419', name: 'Español (Latinoamérica)' },
	{ code: 'pt-br', name: 'Português (Brasil)' },
	{ code: 'pt-pt', name: 'Português (Portugal)' },
	{ code: 'fr', name: 'Français' },
	{ code: 'de', name: 'Deutsch' },
	{ code: 'it', name: 'Italiano' },
	{ code: 'nl', name: 'Nederlands' },
	{ code: 'sv', name: 'Svenska' },
	{ code: 'nb', name: 'Norsk bokmål' },
	{ code: 'da', name: 'Dansk' },
	{ code: 'fi', name: 'Suomi' },
	{ code: 'ru', name: 'Русский' },
	{ code: 'uk', name: 'Українська' },
	{ code: 'pl', name: 'Polski' },
	{ code: 'cs', name: 'Čeština' },
	{ code: 'hu', name: 'Magyar' },
	{ code: 'ro', name: 'Română' },
	{ code: 'el', name: 'Ελληνικά' },
	{ code: 'sk', name: 'Slovenčina' },
	{ code: 'bg', name: 'Български' },
	{ code: 'sr', name: 'Српски' },
	{ code: 'hr', name: 'Hrvatski' },
	{ code: 'bs', name: 'Bosanski' },
	{ code: 'sl', name: 'Slovenščina' },
	{ code: 'ca', name: 'Català' },
	{ code: 'eu', name: 'Euskara' },
	{ code: 'lt', name: 'Lietuvių' },
	{ code: 'lv', name: 'Latviešu' },
	{ code: 'et', name: 'Eesti' },
	{ code: 'is', name: 'Íslenska' },
	{ code: 'zh-cn', name: '简体中文' },
	{ code: 'zh-tw', name: '繁體中文' },
	{ code: 'ja', name: '日本語' },
	{ code: 'ko', name: '한국어' },
	{ code: 'hi', name: 'हिन्दी' },
	{ code: 'bn', name: 'বাংলা' },
	{ code: 'ta', name: 'தமிழ்' },
	{ code: 'te', name: 'తెలుగు' },
	{ code: 'ml', name: 'മലയാളം' },
	{ code: 'id', name: 'Bahasa Indonesia' },
	{ code: 'ms', name: 'Bahasa Melayu' },
	{ code: 'fil', name: 'Filipino' },
	{ code: 'vi', name: 'Tiếng Việt' },
	{ code: 'th', name: 'ไทย' },
	{ code: 'tr', name: 'Türkçe' },
	{ code: 'he', name: 'עברית' },
	{ code: 'fa', name: 'فارسی' },
	{ code: 'ar', name: 'العربية' },
	{ code: 'ur', name: 'اردو' },
	{ code: 'ps', name: 'پښتو' },
	{ code: 'mr', name: 'मराठी' },
	{ code: 'gu', name: 'ગુજરાતી' },
	{ code: 'kn', name: 'ಕನ್ನಡ' },
	{ code: 'pa', name: 'ਪੰਜਾਬੀ' },
	{ code: 'ne', name: 'नेपाली' },
	{ code: 'si', name: 'සිංහල' },
	{ code: 'my', name: 'မြန်မာ' },
	{ code: 'km', name: 'ខ្មែរ' },
	{ code: 'am', name: 'አማርኛ' },
	{ code: 'sw', name: 'Kiswahili' },
	{ code: 'zu', name: 'isiZulu' },
	{ code: 'af', name: 'Afrikaans' },
	{ code: 'uz', name: 'Oʻzbekcha' },
	{ code: 'kk', name: 'Қазақ тілі' },
	{ code: 'az', name: 'Azərbaycanca' },
	{ code: 'ka', name: 'ქართული' },
	{ code: 'hy', name: 'Հայերեն' },
	{ code: 'mn', name: 'Монгол' },
	{ code: 'sq', name: 'Shqip' },
	{ code: 'mk', name: 'Македонски' },
	{ code: 'gl', name: 'Galego' },
	{ code: 'cy', name: 'Cymraeg' },
	{ code: 'fr-ca', name: 'Français (Canada)' },
	{ code: 'be', name: 'Беларуская' },
	{ code: 'ga', name: 'Gaeilge' },
	{ code: 'lb', name: 'Lëtzebuergesch' },
	{ code: 'mt', name: 'Malti' },
	{ code: 'nn', name: 'Norsk nynorsk' },
	{ code: 'eo', name: 'Esperanto' },
	{ code: 'ku', name: 'Kurdî (Kurmancî)' },
	{ code: 'ky', name: 'Кыргызча' },
	{ code: 'lo', name: 'ລາວ' },
	{ code: 'tg', name: 'Тоҷикӣ' },
	{ code: 'as', name: 'অসমীয়া' },
	{ code: 'ceb', name: 'Cebuano' },
	{ code: 'jv', name: 'Basa Jawa' },
	{ code: 'or', name: 'ଓଡ଼ିଆ' },
	{ code: 'su', name: 'Basa Sunda' }
];

const KEY = 'holyarrs-lang';
const RTL = new Set<Locale>(['ar', 'he', 'fa', 'ur', 'ps']);
type Words = Record<string, string>;
// One file per module per language (messages/<lang>/<module>.json), so the words sit beside each other but never collide.
const en: Words = merge(import.meta.glob<{ default: Words }>('./messages/en/*.json', { eager: true }));
// Each other language is one pack (scripts/pack-lang.mjs): only the lines, in sorted English key order. fit names the key list this build's packs must match.
const fit = (Object.values(import.meta.glob<{ fit: string }>('./packs/fit.json', { eager: true, import: 'default' }))[0] ?? { fit: '' }).fit;
const ORDER = Object.keys(en).sort();

export const lang = $state<{ value: Locale; choice: LocaleChoice; words: Record<string, string> }>({
	value: 'en',
	choice: 'auto',
	words: en
});

/** A language asked for whose pack is not installed on the server yet (it shows in English meanwhile); null when none. */
export const langPack = $state<{ missing: Locale | null; stale: Locale | null }>({ missing: null, stale: null });

/** The English line for `key`; undefined when there is none. */
export const englishLine = (key: string): string | undefined => en[key];

/** The line for `key` in the current language, with {name} filled from `vars`. */
export function t(key: string, vars?: Record<string, string | number>): string {
	const line = lang.words[key] ?? en[key] ?? key;
	return vars ? line.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m)) : line;
}

/** The key for a number's plural form in a language: `base.one`, `base.few`, `base.other`... Every form exists in every language. */
export function pluralKey(base: string, n: number, l: string = lang.value): string {
	return `${base}.${new Intl.PluralRules(l === 'en' ? 'en' : bcp47(l as Locale)).select(n)}`;
}

/** A counted line whose single key was split into plural forms: a pack that has only the old line keeps showing it until it gains the forms. */
export function pluralOr(base: string, n: number, old: string, vars?: Record<string, string | number>): string {
	const k = pluralKey(base, n);
	return t(lang.value !== 'en' && lang.words[k] === en[k] && lang.words[old] !== undefined && lang.words[old] !== en[old] ? old : k, vars);
}

/** A counted line with the right plural form for the app's language; a form English doesn't list reads as `other`. */
export function tn(base: string, n: number): string {
	const k = pluralKey(base, n);
	return t(k in en ? k : `${base}.other`, { n });
}

/** A path or other left-to-right text kept in its own order inside a right-to-left line (Arabic, Hebrew, Persian); unchanged elsewhere. */
export function ltr(s: string): string {
	// Left-to-right isolate (U+2066) ... pop directional isolate (U+2069).
	return RTL.has(lang.value) ? String.fromCharCode(0x2066) + s + String.fromCharCode(0x2069) : s;
}

// Chrome has no dates or numbers for these and would use its own language (English months on a Nynorsk page): the closest one it knows.
const DATES_NEAR: Partial<Record<Locale, string>> = { nn: 'nb', lb: 'de', ky: 'ru', tg: 'ru', ceb: 'fil', jv: 'id', su: 'id', as: 'en-IN', or: 'en-IN' };

/** The BCP-47 tag for dates and numbers in the app's language. English keeps the browser's own English (en-GB stays en-GB), or `en` when given. */
export function appLocale(en?: string): string | undefined {
	if (lang.value === 'en') {
		const b = typeof navigator === 'undefined' ? '' : navigator.language ?? '';
		return en ?? (b.toLowerCase().startsWith('en') ? b : 'en');
	}
	// Thai defaults to the Buddhist calendar (2026 shows as 2569); air dates and release years must match the rest of the app.
	if (lang.value === 'th') return 'th-TH-u-ca-gregory';
	const tag = bcp47(lang.value);
	const known = (l: string) => Intl.DateTimeFormat.supportedLocalesOf(l).length > 0;
	// Firefox and Safari know these two only in part: countries and languages would show as codes ("KR").
	if (lang.value === 'ceb' || lang.value === 'su') return DATES_NEAR[lang.value];
	// Assamese dates come with digits of their own, the rest of the app writes 0 to 9.
	if (known(tag)) return lang.value === 'as' ? 'as-u-nu-latn' : tag;
	// Otherwise the browser uses the device's language. When it lacks that one too (a phone set to Irish), dates read "2026 M09 9": English then.
	return DATES_NEAR[lang.value] ?? (known(new Intl.DateTimeFormat().resolvedOptions().locale) ? tag : 'en-GB');
}

function bcp47(l: Locale): string {
	const [a, b] = l.split('-');
	return b ? `${a}-${b.toUpperCase()}` : l;
}

// The choice picked last in this visit; null until the app starts.
let picked: LocaleChoice | null = null;

// The browser's next language, shown while its first one has no pack here. Kept in this browser, because a page asks for
// its titles before the packs were read; undefined until then.
const STAND_IN = 'holyarrs-lang-stand-in';
let standIn: Locale | null | undefined;

function setStandIn(l: Locale | null): void {
	standIn = l;
	try {
		if (l) localStorage.setItem(STAND_IN, l);
		else localStorage.removeItem(STAND_IN);
	} catch {
		// Without storage the first titles come in the browser's first language.
	}
}

function keptStandIn(): Locale | undefined {
	try {
		const kept = localStorage.getItem(STAND_IN);
		return browserLocales().find((l) => l === kept);
	} catch {
		return undefined;
	}
}

/** The language the app is shown in (or is loading): the server sends titles and synopses in it. */
export function appLanguage(): Locale {
	const c = picked ?? storedChoice();
	return c === 'auto' ? ((standIn === undefined ? keptStandIn() : standIn) ?? browserLocale()) : c;
}

/** Picks a language; 'auto' follows the browser. Saved in this browser so the first paint is right. */
export async function setLang(choice: LocaleChoice): Promise<void> {
	picked = choice;
	lang.choice = choice;
	try {
		if (choice === 'auto') localStorage.removeItem(KEY);
		else localStorage.setItem(KEY, choice);
	} catch {
		// Private windows may refuse storage; the choice then lasts this visit.
	}
	await use(choice === 'auto' ? browserLocale() : choice);
}

/** Reads the saved or browser language at start. */
export function startLang(): Promise<void> {
	return setLang(storedChoice());
}

/** The closest supported language to what the browser asks for. */
export function browserLocale(asked?: readonly string[]): Locale {
	return browserLocales(asked)[0] ?? 'en';
}

/** Every supported language the browser asks for, first one first. */
function browserLocales(asked: readonly string[] = typeof navigator === 'undefined' ? [] : navigator.languages ?? [navigator.language]): Locale[] {
	return [...new Set(asked.map(closest).filter((l) => l !== null))];
}

function closest(a: string): Locale | null {
	const l = a.toLowerCase();
	const exact = LOCALES.find((x) => x.code === l);
	if (exact) return exact.code;
	const [b, region = ''] = l.split('-');
	// Spain keeps es; every other region's Spanish reads Latin American.
	if (b === 'es') return ['', 'es', 'ea', 'ic', 'gq'].includes(region) ? 'es' : 'es-419';
	if (b === 'pt') return ['br', ''].includes(region) ? 'pt-br' : 'pt-pt';
	if (b === 'zh') return /^(tw|hk|mo|hant)/.test(l.slice(3)) ? 'zh-tw' : 'zh-cn';
	if (b === 'no') return 'nb';
	// Firefox calls Kurmanji kmr. Kurdish in Arabic letters (ku-Arab-IQ) is Sorani, another language.
	if (b === 'kmr') return 'ku';
	if (b === 'ku' && /-(arab|iq|ir)\b/.test(l)) return null;
	if (b === 'iw') return 'he';
	if (b === 'in') return 'id';
	if (b === 'jw') return 'jv';
	if (b === 'tl') return 'fil';
	if (b === 'sh') return 'sr';
	const base = LOCALES.find((x) => x.code === l.split('-')[0]);
	return base ? base.code : null;
}

export function isLocaleChoice(v: unknown): v is LocaleChoice {
	return v === 'auto' || LOCALES.some((x) => x.code === v);
}

// The language asked for last; a slower earlier load never overwrites it.
let want: Locale = 'en';

// A language close to one that existed before it: until its own pack is installed, its readers keep that one, not English.
const NEAR: Partial<Record<Locale, Locale>> = { 'es-419': 'es', nn: 'nb' };

// What to read when a language's own pack is missing: the one close to it, then what else the browser asks for, up to English.
// A browser on Belarusian, then Russian keeps an installed Russian.
function insteadOf(l: Locale): Locale[] {
	const next = lang.choice === 'auto' ? browserLocales() : [];
	const en = next.indexOf('en');
	return [...(NEAR[l] ? [NEAR[l]] : []), ...(en < 0 ? next : next.slice(0, en)).filter((x) => x !== l && x !== NEAR[l])];
}

async function use(l: Locale): Promise<void> {
	want = l;
	let shown = l;
	let words: Record<string, string> = en;
	if (l !== 'en') {
		let stale = false;
		let got = await readPack(to(`/api/v1/languages/${l}/pack`), () => (stale = true));
		if (want !== l) return;
		langPack.missing = got ? null : l;
		langPack.stale = stale ? l : null;
		for (const next of got ? [] : insteadOf(l)) {
			got = await readPack(to(`/api/v1/languages/${next}/pack`));
			if (want !== l) return;
			if (!got) continue;
			if (next !== NEAR[l]) shown = next;
			break;
		}
		if (got) words = got;
		else shown = 'en';
	} else {
		langPack.missing = null;
		langPack.stale = null;
	}
	setStandIn(shown === l || shown === 'en' ? null : shown);
	lang.value = shown;
	lang.words = words;
	if (typeof document !== 'undefined') {
		document.documentElement.lang = bcp47(shown);
		document.documentElement.dir = RTL.has(shown) ? 'rtl' : 'ltr';
	}
}

/** One language's words from its pack (lines it lacks in English); null when the pack is not installed or doesn't fit this build. */
export async function readPack(url: string | undefined, onStale?: () => void): Promise<Words | null> {
	try {
		if (!url) return null;
		const res = await fetch(url);
		if (!res.ok) return null;
		const p = (await res.json()) as { fit: string; keys?: string[]; values: (string | null)[] };
		// A pack that names its keys fits any build: it fills the lines both know and the rest stay English. One without
		// keys is positional and only fits the key list it was built from.
		const named = Array.isArray(p.keys) && Array.isArray(p.values) && p.keys.length === p.values.length;
		if (!named && (p.fit !== fit || !Array.isArray(p.values) || p.values.length !== ORDER.length)) {
			onStale?.();
			return null;
		}
		const got: Words = {};
		const keys = named ? p.keys! : ORDER;
		keys.forEach((k, i) => {
			const v = p.values[i];
			if (typeof v === 'string' && k in en) got[k] = v;
		});
		return { ...en, ...got };
	} catch {
		return null;
	}
}

/** Shows the current choice again, after its pack was installed. */
export function reloadLang(): Promise<void> {
	standIn = null;
	return use(appLanguage());
}

function storedChoice(): LocaleChoice {
	try {
		const v = localStorage.getItem(KEY);
		return isLocaleChoice(v) ? v : 'auto';
	} catch {
		return 'auto';
	}
}

function merge(files: Record<string, { default: Words }>): Words {
	return Object.assign({}, ...Object.values(files).map((f) => f.default));
}
