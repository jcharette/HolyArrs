import { describe, expect, it } from 'vitest';
import { copyPills, MAIN, planApprove, siblings } from './approve-copies.ts';
import { ownerRow } from './quality-row.ts';
import type { Ask } from '#lib/core/types.ts';

const row = ownerRow(
	[
		{ id: 'standard', name: '', extra: false, pick_rules_id: 1 },
		{ id: '4k', name: '', extra: true, pick_rules_id: 2 }
	],
	[{ id: 9, name: 'Old Shows' }],
	{ quality: 'standard' }
);
const ask = (id: number, quality: string) => ({ id, kind: 'movie', tmdb_id: '7', state: 'asked', quality, four_k: quality === '4k' }) as Ask;
const oldShows = row.pills.find((p) => p.label === 'Old Shows')!;
const base = { rulesId: 0, langs: [], note: '' };
const plan = (a: Ask, others: Ask[], ticked: string[]) => planApprove({ ask: a, others, pills: row.pills, ticked, main: oldShows, folderId: 5, base });

describe('approve copies', () => {
	it('finds the other waiting requests of the title', () => {
		const list = [ask(1, 'standard'), ask(2, '4k'), { ...ask(3, '4k'), state: 'turned_down' } as Ask, { ...ask(4, '4k'), tmdb_id: '8' }];
		expect(siblings(list[0], list).map((a) => a.id)).toEqual([2]);
	});
	it('ticks only where there is a copy kept apart', () => {
		expect(copyPills(row.pills, 'Main').map((p) => p.key)).toEqual([MAIN, '4k']);
		expect(copyPills(row.pills.filter((p) => !p.extra), 'Main')).toEqual([]);
	});
	it('approves the main copy and declines an unticked 4K request', () => {
		const out = plan(ask(1, 'standard'), [ask(2, '4k')], [MAIN]);
		expect(out.map((d) => [d.ask.id, d.mode])).toEqual([[1, 'approve'], [2, 'turn_down']]);
		expect(out[0].opt).toMatchObject({ quality: 'standard', rulesId: 9, folderId: 5 });
	});
	it('approves both, the main copy first, the folder on it alone', () => {
		const out = plan(ask(2, '4k'), [ask(1, 'standard')], ['4k', MAIN]);
		expect(out.map((d) => [d.ask.id, d.opt?.folderId])).toEqual([[1, 5], [2, 0]]);
	});
	it('adds a copy nobody asked for along with the request', () => {
		const out = plan(ask(1, 'standard'), [], [MAIN, '4k']);
		expect(out).toHaveLength(1);
		expect(out[0].opt?.also).toEqual([{ quality: '4k', pick_rules_id: 0, library_folder_id: 0 }]);
	});
	it('approves this request as the only ticked copy', () => {
		const out = plan(ask(1, 'standard'), [], ['4k']);
		expect(out.map((d) => [d.ask.id, d.mode])).toEqual([[1, 'approve']]);
		expect(out[0].opt).toMatchObject({ quality: '4k', folderId: 5 });
	});
	it('declines this request when only the other copy is ticked', () => {
		const out = plan(ask(1, 'standard'), [ask(2, '4k')], ['4k']);
		expect(out.map((d) => [d.ask.id, d.mode])).toEqual([[2, 'approve'], [1, 'turn_down']]);
	});
	it('leaves a request for other seasons waiting', () => {
		const show = (id: number, season: number, quality = 'standard') => ({ ...ask(id, quality), kind: 'show', seasons: [season] }) as Ask;
		const list = [show(1, 3), show(2, 4), show(3, 4, '4k'), show(4, 3, '4k')];
		expect(siblings(list[0], list).map((a) => a.id)).toEqual([4]);
		// 4K ticked: the seasons opened get it, not the ones somebody else asked for.
		const [out, ...more] = plan(list[0], siblings(list[0], list.slice(0, 3)), [MAIN, '4k']);
		expect([out.ask.id, out.mode, out.opt?.also?.length, more.length]).toEqual([1, 'approve', 1, 0]);
	});
	it('names the declined copy', () => {
		const out = plan(ask(1, 'standard'), [ask(2, '4k')], [MAIN]);
		expect(out[1].label).toBe(row.pills.find((p) => p.key === '4k')!.label);
	});
	it('never declines a request it was not shown', () => {
		// A 4K request that came in after the sheet opened is not in others: it stays waiting.
		const out = plan(ask(1, 'standard'), [], [MAIN]);
		expect(out.map((d) => [d.ask.id, d.mode])).toEqual([[1, 'approve']]);
	});
	it('a 4K request with the main copy ticked sends the main copy along', () => {
		const out = plan(ask(2, '4k'), [], ['4k', MAIN]);
		expect(out.map((d) => [d.ask.id, d.mode])).toEqual([[2, 'approve']]);
		expect(out[0].opt?.also).toEqual([{ quality: 'standard', pick_rules_id: 9, library_folder_id: 5 }]);
	});
});
