import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it } from 'vitest';
import en from './messages/en/server-lines.json';
import { lang } from './i18n.svelte.ts';
import { indexerCheck, indexerCheckOf, serverWords } from './server-words.ts';
import { pinned } from '../../alerts/attention-alerts.ts';
import { checkName } from '../../health/checks.ts';

const start = { value: lang.value, words: lang.words };
afterEach(() => {
	lang.value = start.value;
	lang.words = start.words;
});

describe('a genre inside a row title', () => {
	it('is small where nouns are, and keeps its capital in German and Luxembourgish', () => {
		for (const [code, more, title] of [['nn', 'Meir {genre}', 'Meir drama'], ['de', 'Mehr {genre}', 'Mehr Drama'], ['lb', 'Méi {genre}', 'Méi Drama']] as const) {
			lang.value = code;
			lang.words = { 'server.titles.more': more, 'server.metadata.drama': 'Drama' };
			expect(serverWords('More drama'), code).toBe(title);
		}
	});
});

describe('feed monitoring warnings', () => {
	const message = 'No turned-on Source watches its newest list, so new releases are found only by searches';
	const status = `Sources: ${message}`;

	it('shows the same setting and advice for stored messages and Settings status in English', () => {
		expect(serverWords(message)).toContain('Turn on RSS monitoring');
		expect(serverWords(status)).toBe(`Indexers: ${serverWords(message)}`);
	});

	it('uses the Indexers label only for the feed warning, even when the bell splits it', () => {
		lang.value = 'de';
		lang.words = {
			'health.groups.sources': 'Indexer',
			'health.check.feed': 'Aktiviere die {setting}.',
			'settings.sources.newest': 'RSS-Überwachung',
			'server.migrate.sources': 'Quellen'
		};
		const body = 'Aktiviere die RSS-Überwachung.';
		expect(serverWords(message)).toBe(body);
		expect(serverWords(status)).toBe(`Indexer: ${body}`);
		expect(serverWords('Sources')).toBe('Quellen');
		const href = '/settings/sources';
		const [feed, other] = pinned([status, 'Sources: Other warning'].map((text) => ({ text, href, group: 'copies', severity: 'warning' })), [{ href, label: 'Indexer' }]);
		expect(feed).toMatchObject({ title: 'Indexer', body });
		expect(other).toMatchObject({ title: 'Sources', body: 'Other warning' });
	});
});

describe('the lines of the Spanish audit (#2053)', () => {
	it('knows the schedule, part and import lines, and reasons sent as one line', () => {
		lang.value = 'es';
		lang.words = Object.fromEntries(Object.entries(en as Record<string, string>).map(([k, v]) => [k, `es:${v}`]));
		for (const line of ['Stranded imports', 'Music is off.', 'Removes deleted files whose keep time is over.', 'Trailer reader, last good lookup 2 Jan 15:04 UTC', 'before updating from 1.0.0 to 1.1.0', 'holds S02E15']) expect(serverWords(line)).toMatch(/^es:/);
		expect(serverWords('Heat (1995) by clean name and year; holds S02E15')).toBe('es:Heat (1995) by clean name and year; es:holds S02E15');
		expect(serverWords('Heat (1995) by clean name and year; something else')).toContain('something else');
	});

	it('names a missing Downloader and never doubles a fixed subject', () => {
		expect(checkName('no_downloader', 'torrent')).toEqual({ label: 'Torrent Downloader', subject: '' });
		expect(checkName('backups', 'Backups').subject).toBe('');
		expect(checkName('source', 'Nyaa').subject).toBe('Nyaa');
	});
});

describe('all-Indexers warnings', () => {
	const goSource = readFileSync(new URL('../../../../../backend/internal/health/health.go', import.meta.url), 'utf8');
	const old = {
		'sources:feed': 'No turned-on Source watches its newest list, so new releases are found only by searches',
		'sources:auto': 'No turned-on Source is used for automatic search, so missing items are never searched for on their own'
	};

	it('the server sends the same English as the app shows, so Alerts and pages agree', () => {
		for (const key of ['sources:feed', 'sources:auto']) {
			const { message } = indexerCheck(key)!;
			expect(goSource).toContain(`Message: "${message}"`);
			expect(indexerCheckOf(message)).toBe(key);
		}
	});

	it('reads old and new lines, with either subject, and leaves near matches alone', () => {
		for (const [key, line] of Object.entries(old)) {
			const { label, message } = indexerCheck(key)!;
			for (const subject of ['Sources', 'Indexers']) expect(serverWords(`${subject}: ${line}`)).toBe(`${label}: ${message}`);
			expect(serverWords(line)).toBe(message);
			expect(serverWords(`  ${line} `)).toBe(message);
			expect(serverWords(line + ' now')).toBe(line + ' now');
			expect(serverWords(`Downloaders: ${line}`)).toBe(`Downloaders: ${line}`);
		}
		expect(indexerCheck('source:1')).toBeNull();
		expect(indexerCheck(undefined)).toBeNull();
		expect(indexerCheckOf('')).toBeNull();
	});

	it('shows the automatic search warning in the picked language', () => {
		lang.value = 'de';
		lang.words = { 'health.groups.sources': 'Indexer', 'health.check.auto': 'Aktiviere die {setting}.', 'settings.sources.auto': 'Automatische Suche' };
		expect(serverWords(`Sources: ${old['sources:auto']}`)).toBe('Indexer: Aktiviere die Automatische Suche.');
	});
});
