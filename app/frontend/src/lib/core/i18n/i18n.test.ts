import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { existsSync, readFileSync } from 'node:fs';
import { readFile, readdir } from 'node:fs/promises';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { appLocale, browserLocale, lang, langPack, LOCALES, readPack, setLang, tn } from './i18n.svelte.ts';

const here = fileURLToPath(new URL('.', import.meta.url));
const src = join(here, '..', '..', '..');
const messages = join(here, 'messages');

// Every message file and source file is read once, in parallel, before the tests
// start; the tests then only compare in memory. Reading them one by one inside the
// tests took seconds under a full parallel run and hit the 5 s test limit.
type Words = Record<string, string>;
async function readWords(dir: string): Promise<Words> {
	const names = (await readdir(dir)).filter((f) => f.endsWith('.json'));
	return Object.assign({}, ...(await Promise.all(names.map(async (f) => JSON.parse(await readFile(join(dir, f), 'utf8')) as Words))));
}
const en = await readWords(join(messages, 'en'));

async function sourceFiles(dir: string): Promise<string[]> {
	const found = await Promise.all(
		(await readdir(dir, { withFileTypes: true })).map(async (e) => {
			const p = join(dir, e.name);
			if (e.isDirectory()) return sourceFiles(p);
			return /\.(svelte|ts)$/.test(e.name) && !e.name.endsWith('.test.ts') ? [p] : [];
		})
	);
	return found.flat();
}
const sources = await Promise.all((await sourceFiles(src)).map(async (f) => ({ f, text: await readFile(f, 'utf8') })));

describe('message keys', () => {
	it('every literal key in the code has an English line', () => {
		expect(Object.keys(en).length).toBeGreaterThan(0);
		const missing: string[] = [];
		for (const { f, text } of sources) {
			for (const m of text.matchAll(/\b(?:t|say|tr)\('([a-z][\w-]*(?:\.[\w-]+)+)'\s*[,)]/g)) if (!(m[1] in en)) missing.push(`${m[1]} (${f.slice(src.length + 1)})`);
			for (const m of text.matchAll(/<Words\s+key="([^"]+)"/g)) if (!(m[1] in en)) missing.push(`${m[1]} (${f.slice(src.length + 1)})`);
		}
		expect(missing).toEqual([]);
	});
});

// English has only the forms for 1 and for every other number of most counted lines; Russian, Irish or Maltese ask for more.
describe('tn', () => {
	const bases = [...new Set(sources.flatMap(({ text }) => [...text.matchAll(/\btn\('([\w.-]+)'/g)].map((m) => m[1])))];
	afterEach(() => {
		lang.value = 'en';
	});

	it('never shows a key instead of words, for any number in any language', () => {
		expect(bases.length).toBeGreaterThan(5);
		const raw: string[] = [];
		for (const { code } of LOCALES) {
			lang.value = code;
			for (const base of bases) for (const n of [0, 1, 2, 3, 5, 11, 21, 100]) if (tn(base, n).includes(base)) raw.push(`${code} ${n}: ${tn(base, n)}`);
		}
		expect(raw).toEqual([]);
	});

	it('still uses the form a line has for the number', () => {
		lang.value = 'ru';
		expect(tn('mediafiles.unit.file', 1)).toBe('1 file');
		expect(tn('mediafiles.unit.file', 3)).toBe('3 files');
		expect(tn('mediafiles.unit.file', 21)).toBe('21 file'); // Russian counts 21 as "one"; its own line fits that
	});
});

describe('appLocale', () => {
	afterEach(() => {
		lang.value = 'en';
		vi.restoreAllMocks();
	});

	it('uses the closest language for dates when the browser lacks nn or lb, as Chrome does', () => {
		lang.value = 'nn';
		expect(appLocale()).toBe('nn');
		vi.spyOn(Intl.DateTimeFormat, 'supportedLocalesOf').mockImplementation((l) => [l].flat().map(String).filter((x) => /^(en|de|nb)/.test(x)));
		expect(appLocale()).toBe('nb');
		lang.value = 'lb';
		expect(appLocale()).toBe('de');
		lang.value = 'ga';
		expect(appLocale()).toBe('ga');
	});

	it('shows country names and digits people can read in Cebuano, Sundanese and Assamese', () => {
		lang.value = 'su';
		expect(appLocale()).toBe('id');
		lang.value = 'ceb';
		expect(new Intl.DisplayNames(appLocale()!, { type: 'language' }).of('nb')).not.toBe('nb');
		lang.value = 'as';
		expect(new Date(Date.UTC(2026, 11, 25)).toLocaleDateString(appLocale(), { day: 'numeric', month: 'long', timeZone: 'UTC' })).toMatch(/25/);
		vi.spyOn(Intl.DateTimeFormat, 'supportedLocalesOf').mockReturnValue([]);
		expect(appLocale()).toBe('en-IN');
		lang.value = 'jv';
		expect(appLocale()).toBe('id');
	});

	it('shows English dates when the browser knows neither the language nor the device language', () => {
		vi.spyOn(Intl.DateTimeFormat, 'supportedLocalesOf').mockReturnValue([]);
		lang.value = 'ga';
		expect(appLocale()).toBe('en-GB');
		lang.value = 'lb';
		expect(appLocale()).toBe('de');
		lang.value = 'tg';
		expect(appLocale()).toBe('ru');
	});
});

describe('browserLocale', () => {
	it('maps browser languages to the closest one the app has', () => {
		expect(browserLocale(['pt-PT'])).toBe('pt-pt');
		expect(browserLocale(['es'])).toBe('es');
		expect(browserLocale(['es-ES'])).toBe('es');
		expect(browserLocale(['es-MX'])).toBe('es-419');
		expect(browserLocale(['es-AR'])).toBe('es-419');
		expect(browserLocale(['es-US'])).toBe('es-419');
		expect(browserLocale(['es-419'])).toBe('es-419');
		expect(browserLocale(['eu-ES'])).toBe('eu');
		expect(browserLocale(['pt-BR'])).toBe('pt-br');
		expect(browserLocale(['pt'])).toBe('pt-br');
		expect(browserLocale(['zh-TW'])).toBe('zh-tw');
		expect(browserLocale(['zh-HK'])).toBe('zh-tw');
		expect(browserLocale(['zh-Hant-TW'])).toBe('zh-tw');
		expect(browserLocale(['zh-CN'])).toBe('zh-cn');
		expect(browserLocale(['zh'])).toBe('zh-cn');
		expect(browserLocale(['no'])).toBe('nb');
		expect(browserLocale(['nn-NO'])).toBe('nn');
		expect(browserLocale(['nn'])).toBe('nn');
		expect(browserLocale(['nb-NO'])).toBe('nb');
		expect(browserLocale(['he-IL'])).toBe('he');
		expect(browserLocale(['iw'])).toBe('he');
		expect(browserLocale(['sv-SE'])).toBe('sv');
		expect(browserLocale(['th-TH'])).toBe('th');
		expect(browserLocale(['ar-EG'])).toBe('ar');
		expect(browserLocale(['uk-UA'])).toBe('uk');
		expect(browserLocale(['it-IT'])).toBe('it');
		expect(browserLocale(['nl-BE'])).toBe('nl');
		expect(browserLocale(['pl-PL'])).toBe('pl');
		expect(browserLocale(['tr-TR'])).toBe('tr');
		expect(browserLocale(['bs-Latn-BA'])).toBe('bs');
		expect(browserLocale(['sl-SI'])).toBe('sl');
		expect(browserLocale(['hr-BA'])).toBe('hr');
		expect(browserLocale(['sr-Latn-BA'])).toBe('sr');
		expect(browserLocale(['sh'])).toBe('sr');
		expect(browserLocale(['be-BY'])).toBe('be');
		expect(browserLocale(['ga-IE'])).toBe('ga');
		expect(browserLocale(['lb-LU'])).toBe('lb');
		expect(browserLocale(['mt-MT'])).toBe('mt');
		expect(browserLocale(['eo'])).toBe('eo');
		expect(browserLocale(['ku-TR'])).toBe('ku');
		expect(browserLocale(['ku-Latn-TR'])).toBe('ku');
		expect(browserLocale(['kmr'])).toBe('ku');
		expect(browserLocale(['ku-Arab-IQ', 'ar'])).toBe('ar');
		expect(browserLocale(['ku-IQ', 'ar'])).toBe('ar');
		expect(browserLocale(['ku-IR', 'fa'])).toBe('fa');
		expect(browserLocale(['ckb-IQ'])).toBe('en');
		expect(browserLocale(['ky-KG'])).toBe('ky');
		expect(browserLocale(['lo-LA'])).toBe('lo');
		expect(browserLocale(['tg-Cyrl-TJ', 'ru'])).toBe('tg');
		expect(browserLocale(['as-IN'])).toBe('as');
		expect(browserLocale(['ceb-PH', 'fil'])).toBe('ceb');
		expect(browserLocale(['jv-ID'])).toBe('jv');
		expect(browserLocale(['jw', 'id'])).toBe('jv');
		expect(browserLocale(['or-IN'])).toBe('or');
		expect(browserLocale(['su-Latn-ID', 'id'])).toBe('su');
		expect(browserLocale(['xx'])).toBe('en');
		expect(browserLocale(['xx', 'de-AT'])).toBe('de');
	});
});

describe('readPack', () => {
	const fitFile = join(here, 'packs', 'fit.json');
	const fit = existsSync(fitFile) ? (JSON.parse(readFileSync(fitFile, 'utf8')) as { fit: string }).fit : '';
	const asked: string[] = [];
	const answer = (status: number, body: unknown = {}) =>
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string) => {
				asked.push(url);
				return new Response(JSON.stringify(body), { status });
			})
		);
	const reload = vi.fn();
	beforeEach(() => {
		asked.length = 0;
		reload.mockReset();
		vi.stubGlobal('location', { reload });
		vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => {}, removeItem: () => {} });
	});
	afterEach(() => vi.unstubAllGlobals());

	it('shows English without reloading when the pack is not installed', async () => {
		answer(404);
		expect(await readPack('/api/v1/languages/fr/pack')).toBeNull();
		expect(reload).not.toHaveBeenCalled();
	});

	it('refuses a pack built for other keys', async () => {
		answer(200, { lang: 'fr', app: '1.2.1', fit: 'not-this-build', values: [] });
		expect(await readPack('/api/v1/languages/fr/pack')).toBeNull();
	});

	it('takes every line a pack names even when this build has moved on', async () => {
		answer(200, { lang: 'fr', app: '1.0.0', fit: 'older-build', keys: ['gone.key', Object.keys(en).sort()[0]], values: ['Perdu', 'Bonjour'] });
		const words = await readPack('/api/v1/languages/fr/pack');
		expect(words?.[Object.keys(en).sort()[0]]).toBe('Bonjour');
		expect(words?.['gone.key']).toBeUndefined();
		expect(Object.keys(words ?? {}).length).toBe(Object.keys(en).length);
	});

	it('says when a pack without keys is for another build', async () => {
		answer(200, { lang: 'fr', app: '1.3.6', fit: 'not-this-build', values: [] });
		const stale = vi.fn();
		expect(await readPack('/api/v1/languages/fr/pack', stale)).toBeNull();
		expect(stale).toHaveBeenCalledOnce();
	});

	it('does not call a missing pack stale', async () => {
		answer(404);
		const stale = vi.fn();
		await readPack('/api/v1/languages/fr/pack', stale);
		expect(stale).not.toHaveBeenCalled();
	});

	it('fills the lines a pack lacks with English', async () => {
		const keys = Object.keys(en).sort();
		answer(200, { lang: 'fr', app: '1.2.1', fit, values: keys.map((k, i) => (i === 0 ? 'Bonjour' : null)) });
		const words = await readPack('/api/v1/languages/fr/pack');
		expect(words ? [words[keys[0]], words[keys[1]]] : words).toEqual(['Bonjour', en[keys[1]]]);
	});

	it('asks the server for the pack and marks it missing when not installed', async () => {
		answer(404);
		await setLang('de');
		expect(asked).toEqual(['/api/v1/languages/de/pack']);
		expect(lang.value).toBe('en');
		expect(langPack.missing).toBe('de');
		await setLang('en');
		expect(langPack.missing).toBeNull();
	});
});
