import { afterEach, describe, expect, it, vi } from 'vitest';
import { appLanguage, lang, langPack, reloadLang, setLang } from './i18n.svelte.ts';

const KEY = 'movies.versions.editionInvalid';

// Only the packs named here are installed; each answers its one line.
function installed(packs: Record<string, string>) {
	vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => {}, removeItem: () => {} });
	vi.stubGlobal(
		'fetch',
		vi.fn(async (url: string) => {
			const code = /\/languages\/([^/]+)\/pack/.exec(url)?.[1] ?? '';
			return code in packs ? new Response(JSON.stringify({ fit: '', keys: [KEY], values: [packs[code]] })) : new Response('{}', { status: 404 });
		})
	);
}

describe('es-419 before its pack is installed', () => {
	afterEach(() => vi.unstubAllGlobals());

	it('shows the Spanish pack and still asks for its own', async () => {
		installed({ es: 'en español' });
		await setLang('es-419');
		expect(lang.value).toBe('es-419');
		expect(lang.words[KEY]).toBe('en español');
		expect(langPack.missing).toBe('es-419');
		await setLang('eu');
		expect(lang.value).toBe('en');
		expect(langPack.missing).toBe('eu');
	});
});

// Up to 1.4.14 a Nynorsk browser read the Bokmål pack. The update must not turn that into English.
describe('nn before its pack is installed', () => {
	afterEach(() => vi.unstubAllGlobals());

	it('shows the Bokmål pack and still asks for its own', async () => {
		installed({ nb: 'på bokmål' });
		await setLang('nn');
		expect(lang.value).toBe('nn');
		expect(lang.words[KEY]).toBe('på bokmål');
		expect(langPack.missing).toBe('nn');
	});

	it('shows its own pack once it is there', async () => {
		installed({ nb: 'på bokmål', nn: 'på nynorsk' });
		await setLang('nn');
		expect(lang.words[KEY]).toBe('på nynorsk');
		expect(langPack.missing).toBeNull();
	});

	it('shows English when neither is installed', async () => {
		installed({});
		await setLang('nn');
		expect(lang.value).toBe('en');
		expect(langPack.missing).toBe('nn');
	});

	it('never shows Nynorsk to a Bokmål reader', async () => {
		installed({ nn: 'på nynorsk' });
		await setLang('nb');
		expect(lang.value).toBe('en');
		expect(langPack.missing).toBe('nb');
	});
});

// be, ga, lb and mt were skipped up to 1.4.14, so a browser on Belarusian, then Russian read the Russian pack.
describe('a browser whose first language has no pack here', () => {
	afterEach(() => vi.unstubAllGlobals());
	const browser = (...languages: string[]) => vi.stubGlobal('navigator', { languages, language: languages[0] });

	it('shows the next installed one it asks for, titles too, and still asks for the first', async () => {
		installed({ ru: 'по-русски' });
		browser('be-BY', 'be', 'pl', 'ru', 'en');
		await setLang('auto');
		expect([lang.value, lang.words[KEY], appLanguage(), langPack.missing]).toEqual(['ru', 'по-русски', 'ru', 'be']);
		installed({ ru: 'по-русски', be: 'па-беларуску' });
		await reloadLang();
		expect([lang.value, lang.words[KEY], appLanguage(), langPack.missing]).toEqual(['be', 'па-беларуску', 'be', null]);
	});

	it('stops at English', async () => {
		installed({ fr: 'en français' });
		browser('lb', 'en', 'fr');
		await setLang('auto');
		expect([lang.value, appLanguage(), langPack.missing]).toEqual(['en', 'lb', 'lb']);
	});

	it('leaves a language picked by hand alone', async () => {
		installed({ ru: 'по-русски' });
		browser('ru');
		await setLang('be');
		expect([lang.value, appLanguage()]).toEqual(['en', 'be']);
	});
});
