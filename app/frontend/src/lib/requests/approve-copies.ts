// Which copies one approval adds: a tick for the main copy and each copy kept apart (4K). The same title asked in
// another copy is a request of its own, so its tick approves or declines that request.
import { askedQuality, type QualityPill } from './quality-row.ts';
import type { DecideOptions } from './board.ts';
import type { Ask } from '#lib/core/types.ts';

/** The tick for the copy every line without its own shares. */
export const MAIN = 'main';

export interface Decision {
	ask: Ask;
	mode: 'approve' | 'turn_down';
	opt?: DecideOptions;
	/** The copy's name, for saying what was declined. */
	label?: string;
}

/** The tick a line belongs to: its own for a copy kept apart, else the main copy. */
export function copyKey(pills: QualityPill[], a: Pick<Ask, 'quality' | 'four_k'>): string {
	const id = askedQuality(a);
	return pills.some((p) => p.key === id && p.extra) ? id : MAIN;
}

/** The other waiting requests for the same movie, or the same seasons of a show. One for other seasons is decided by itself. */
export function siblings(a: Ask, asks: Ask[]): Ask[] {
	if (a.kind === 'artist') return [];
	const same = (b: Ask) => (a.tmdb_id ? b.tmdb_id === a.tmdb_id : !!a.ref && b.ref === a.ref);
	return asks.filter((b) => b.id !== a.id && b.state === 'asked' && b.kind === a.kind && same(b) && sameParts(a, b));
}

/** The ticks: the main copy, then each copy kept apart. Empty when there is only the main copy to add. */
export function copyPills(pills: QualityPill[], mainLabel: string): QualityPill[] {
	const extras = pills.filter((p) => p.extra);
	if (!extras.length) return [];
	const main: QualityPill = { key: MAIN, label: mainLabel, quality: '', rulesId: 0, extra: false, disabled: false, note: '' };
	// tapPill lets a main-copy tile replace another one, and there is just the one here.
	return [main, ...extras];
}

/** The same seasons and episodes asked, so one pick of them fits both requests. */
function sameParts(a: Ask, b: Ask): boolean {
	return !!a.future_only === !!b.future_only && JSON.stringify([a.seasons ?? [], a.episodes ?? []]) === JSON.stringify([b.seasons ?? [], b.episodes ?? []]);
}

/**
 * What Approve does with the ticks. A ticked copy somebody asked for approves their request; one nobody asked for
 * goes along with the first approval; a request whose copy is unticked is declined. With only unasked copies ticked,
 * this request is approved as the first of them. The main copy comes first, so it is the one the title is added with.
 */
export function planApprove(o: {
	ask: Ask;
	others: Ask[];
	pills: QualityPill[];
	ticked: string[];
	/** The main copy's picked line. */
	main?: QualityPill;
	folderId: number;
	base: DecideOptions;
}): Decision[] {
	const asks = [o.ask, ...o.others];
	const ticked = [...o.ticked].sort((x, y) => Number(y === MAIN) - Number(x === MAIN));
	const choice = (key: string) => (key === MAIN ? { quality: o.main?.quality, rulesId: o.main?.rulesId ?? 0 } : { quality: key, rulesId: 0 });
	const out: Decision[] = [];
	const unasked: string[] = [];
	for (const key of ticked) {
		const ask = asks.find((a) => copyKey(o.pills, a) === key);
		if (!ask) {
			unasked.push(key);
			continue;
		}
		const c = choice(key);
		// The folder picked is for the main copy; 4K keeps its own folder unless it is the only one added.
		const folderId = key === ticked[0] ? o.folderId : 0;
		out.push({ ask, mode: 'approve', opt: { ...o.base, ...(c.quality ? { quality: c.quality } : {}), rulesId: c.rulesId, folderId } });
	}
	if (!out.length && unasked.length) {
		const c = choice(unasked.shift()!);
		out.push({ ask: o.ask, mode: 'approve', opt: { ...o.base, ...(c.quality ? { quality: c.quality } : {}), rulesId: c.rulesId, folderId: o.folderId } });
	}
	if (!out.length) return [];
	if (unasked.length) {
		out[0].opt!.also = unasked.map((key) => {
			const c = choice(key);
			return { quality: c.quality ?? '', pick_rules_id: c.rulesId, library_folder_id: key === MAIN ? o.folderId : 0 };
		});
	}
	const used = new Set(out.map((d) => d.ask.id));
	for (const a of asks) {
		const key = copyKey(o.pills, a);
		if (!used.has(a.id) && !o.ticked.includes(key)) out.push({ ask: a, mode: 'turn_down', label: o.pills.find((p) => p.key === askedQuality(a))?.label ?? key });
	}
	return out;
}
