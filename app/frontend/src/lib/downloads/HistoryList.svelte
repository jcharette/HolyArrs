<script lang="ts">
	import { t, appLocale } from '#lib/core/i18n/i18n.svelte.ts';
	// History as the title page shows it: a slim failure strip, one card per day (Today and Yesterday open, older days behind one button), sign-ins and routine work as one row a day that unfolds in place, and the picked event in a full-height panel beside the list. With nothing picked the panel sums up the day. Narrower screens open the event in a bottom sheet.
	import PersonText from '#lib/ui/PersonText.svelte';
	import Poster from '#lib/ui/Poster.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { serverWords } from '#lib/core/i18n/server-words.ts';
	import EventSheet from './HistoryEventSheet.svelte';
	import Detail from './HistoryDetail.svelte';
	import FailedStrip from './HistoryFailed.svelte';
	import Frame from './HistoryFrame.svelte';
	import { EventFeed } from './history-feed.svelte.ts';
	import type { HistoryFilter, HistoryRow } from './history.ts';
	import { artOf, byWhom, clock, dayLabel, rowTier } from './history-kinds.ts';
	import { byDay } from './history-tabs.ts';
	import { dropAiTwins, partOf, rowExtra, rowStep } from './history-search.ts';
	import { sysSplit } from './history-panel.ts';
	import { rowText, type LineContext } from './history-lines.ts';
	import { tick, untrack, type Snippet } from 'svelte';
	import { dateTime } from '../core/format.ts';
	import type { EventRecord, TitleView } from '../core/types.ts';

	let {
		filter,
		kinds,
		titleById,
		empty,
		onall,
		wide,
		phone = false,
		side = false,
		panelId,
		episodeName = $bindable(''),
		total = $bindable(0),
		paused = false,
		people,
		me,
		keep,
		actions
	}: {
		filter: HistoryFilter;
		kinds: string[] | undefined;
		titleById: Map<number, TitleView>;
		empty: { title: string; text: string };
		onall?: () => void;
		/** Wide enough for the details panel beside the days. */
		wide: boolean;
		/** Phone: a row opens in the bottom sheet. */
		phone?: boolean;
		/** The details panel is switched on (it shows only when wide too). */
		side?: boolean;
		panelId: string;
		/** With an episode filter, the episode name from the server. */
		episodeName?: string;
		/** How many Events the server counts for the page's filters. */
		total?: number;
		/** Live is off: news no longer reloads the list. */
		paused?: boolean;
		people?: Map<number, string>;
		me?: number;
		/** Keeps only some Events, a filter the server does not do. */
		keep?: (e: EventRecord) => boolean;
		/** Buttons under the picked row's details. */
		actions: Snippet<[HistoryRow]>;
	} = $props();

	const SIZE = 200;
	const OPEN_DAYS = 2;
	const CAP = 8;
	const feed = new EventFeed(SIZE);
	const reload = () => feed.load(filter, kinds);
	// One reload re-reads every page on screen, so the list never shrinks and grows back.
	const refresh = () => feed.load(filter, kinds, 0, false, Math.min(Math.max(SIZE, feed.events.length), SIZE * 5));
	const queryKey = $derived(JSON.stringify([filter, kinds]));
	let lastQuery = '';
	$effect(() => {
		const key = queryKey;
		if (key === lastQuery) return;
		lastQuery = key;
		untrack(reload);
	});
	$effect(() => {
		if (paused) return;
		return feed.watch(refresh);
	});
	// Turning Live back on catches up once.
	$effect(() => {
		if (!paused) untrack(() => feed.loaded && void refresh());
	});
	$effect(() => {
		episodeName = feed.episode;
		total = feed.total;
	});

	const ctx = $derived<LineContext>({ titles: titleById, people, me });
	const who = (e: EventRecord) => {
		if (e.Actor?.kind === 'ai') return byWhom(e);
		const n = byWhom(e);
		return n !== 'A person' && e.Actor?.kind === 'user' ? n : e.Actor?.kind === 'user' ? (people?.get(e.Actor.id ?? 0) ?? '') : '';
	};

	// Per day: the rows that matter (a failure always does), the sign-ins, and the routine work. A page of routine work only is not folded, because that is what was asked for.
	const days = $derived.by(() => {
		const list = byDay(keep ? dropAiTwins(feed.events).filter(keep) : dropAiTwins(feed.events));
		const allQuiet = list.every((d) => d.rows.every((r) => rowTier(r) === 'routine'));
		return list.map((d) => {
			const main: HistoryRow[] = [];
			const ins: HistoryRow[] = [];
			const quiet: HistoryRow[] = [];
			for (const r of d.rows) {
				if (r.head.Kind === 'signed_in') ins.push(r);
				else if (!allQuiet && rowTier(r) === 'routine' && !rowStep(r).failed) quiet.push(r);
				else main.push(r);
			}
			return { key: d.key, main, ins, quiet, events: d.rows.reduce((n, r) => n + r.events.length, 0), failed: d.rows.filter((r) => rowStep(r).failed).length };
		});
	});
	let older = $state(false);
	const dayShown = $derived(older ? days : days.slice(0, OPEN_DAYS));
	const hidden = $derived(days.length - dayShown.length);
	let more = $state<Record<string, boolean>>({});
	const mainOf = (d: (typeof days)[number]) => (more[d.key] ? d.main : d.main.slice(0, CAP));

	// Rows reachable by keyboard, in the order they show.
	const shown = $derived(dayShown.flatMap((d) => mainOf(d)));
	let pickedKey = $state('');
	// Nothing is picked until the person picks a row; the panel sums up the day meanwhile.
	const picked = $derived(shown.find((r) => r.key === pickedKey) ?? null);
	let sheet = $state<HistoryRow | null>(null);
	let list = $state<HTMLElement>();

	// The panel shows only when wide and switched on; otherwise a picked row opens in place under itself (phones use the sheet).
	const panelOn = $derived(wide && side);
	const inPlace = $derived(!phone && !panelOn);
	function choose(r: HistoryRow) {
		if (phone) sheet = r;
		else pickedKey = pickedKey === r.key ? '' : r.key;
	}
	// The opened row is the row itself, so its title and time are said once; folding brings the row back and keeps the focus on it.
	async function fold(k: string) {
		pickedKey = '';
		await tick();
		list?.querySelector<HTMLElement>(`[data-key="${k}"]`)?.focus();
	}
	async function move(by: number) {
		const i = shown.findIndex((r) => r.key === picked?.key);
		const next = shown[Math.max(0, Math.min(shown.length - 1, i + by))];
		if (!next) return;
		pickedKey = next.key;
		await tick();
		list?.querySelector<HTMLElement>(`[data-key="${next.key}"]`)?.focus();
	}
	function key(e: KeyboardEvent) {
		if (phone || e.altKey || e.ctrlKey || e.metaKey) return;
		if (e.key === 'ArrowDown' || e.key === 'j') {
			e.preventDefault();
			void move(1);
		} else if (e.key === 'ArrowUp' || e.key === 'k') {
			e.preventDefault();
			void move(-1);
		} else if (e.key === 'Escape' && pickedKey) {
			pickedKey = '';
		}
	}

	// What a row says: its title with the part, then the step and one extra piece.
	function look(r: HistoryRow) {
		const e = r.head;
		const w = rowText(r, ctx);
		const s = rowStep(r, w.tag.word);
		const extra = serverWords(rowExtra(r, s, who, w.line));
		const bare = !e.title_name && w.name === 'HolyArrs';
		const split = bare ? sysSplit(r, { ...ctx, titles: titleById }) : null;
		const part = partOf(r);
		const name = bare ? serverWords(split?.name || w.line) || extra || w.name : w.name;
		// A failed row says "Failed" on the right, so its second line is the reason only.
		const second = bare ? serverWords(split?.line ?? '') : (s.failed ? extra : [s.label, extra].filter(Boolean).join(' · '));
		return { title: !bare && part ? `${name} · ${part}` : name, second, failed: s.failed, label: s.label };
	}
	// The small cover: the title's poster, or the first letter for a row about no title.
	function cover(r: HistoryRow, title: string) {
		const e = r.head;
		if (!e.title_name) return null;
		const kind = e.TitleID ? titleById.get(e.TitleID)?.kind : undefined;
		return { src: artOf(e, titleById), name: e.title_name, square: kind === 'artist' || kind === 'album' };
	}
	const initial = (s: string) => Array.from(s.replace(/^\W+/u, ''))[0]?.toLocaleUpperCase(appLocale('en-US')) ?? '';
	function people_(rows: HistoryRow[]): string {
		const names = [...new Set(rows.map((r) => who(r.head)).filter(Boolean))];
		return names.length > 1 ? t('downloads.hav.people', { n: names.length }) : (names[0] ?? '');
	}
	const lastAt = (rows: HistoryRow[]) => clock(rows.reduce((a, r) => (r.head.At > a ? r.head.At : a), rows[0].head.At));

	// Sign-ins and routine work unfold in place under their row. Sign-ins group by hour, routine work shows the newest few and grows in the page.
	let quietOpen = $state<Record<string, boolean>>({});
	let hourOpen = $state<Record<string, boolean>>({});
	let quietAll = $state<Record<string, boolean>>({});
	const QUIET_CAP = 10;
	const flip = (m: Record<string, boolean>, k: string) => ({ ...m, [k]: !m[k] });
	function byHour(rows: HistoryRow[]) {
		const m = new Map<number, HistoryRow[]>();
		for (const r of rows) {
			const h = new Date(r.head.At).getHours();
			m.set(h, [...(m.get(h) ?? []), r]);
		}
		return [...m.entries()].sort((x, y) => y[0] - x[0]);
	}
	const signText = (d: (typeof days)[number]) => [t(d.ins.length === 1 ? 'downloads.hav.signInOne' : 'downloads.hav.signIns', { n: d.ins.length }), people_(d.ins)].filter(Boolean).join(' · ');
	const quietText = (d: (typeof days)[number]) => `${t('downloads.hdays.routine')} · ${t('downloads.hdays.updates', { count: d.quiet.length })}`;

	// The panel with nothing picked: the first day shown, counted from the Events on screen.
	const sum = $derived.by(() => {
		const d = dayShown[0];
		if (!d) return null;
		const rows = [...d.main, ...d.ins, ...d.quiet];
		const has = (r: HistoryRow, re: RegExp) => r.events.some((e) => re.test(e.Kind));
		const tiles = [
			{ key: 'imported', n: rows.filter((r) => has(r, /^(import_(done|partly_done)|file_replaced)$/)).length, warn: false },
			{ key: 'grabbed', n: rows.filter((r) => has(r, /^release_chosen(_by_hand)?$/)).length, warn: false },
			{ key: 'subtitles', n: rows.filter((r) => has(r, /^subtitle_(saved|upgraded)$/)).length, warn: false },
			{ key: 'failed', n: d.failed, warn: true }
		].filter((x) => x.n > 0);
		const hours = Array<number>(24).fill(0);
		const bad = Array<boolean>(24).fill(false);
		for (const r of rows) {
			for (const e of r.events) hours[new Date(e.At).getHours()]++;
			if (rowStep(r).failed) bad[new Date(r.head.At).getHours()] = true;
		}
		const top = Math.max(1, ...hours);
		const bars = hours.map((n, h) => ({ h: n ? Math.max(8, Math.round((n / top) * 100)) : 4, w: bad[h] }));
		const by = new Map<string, { si: number; rq: number; ch: number }>();
		for (const r of rows)
			for (const e of r.events) {
				const n = who(e);
				if (!n) continue;
				const c = by.get(n) ?? { si: 0, rq: 0, ch: 0 };
				if (e.Kind === 'signed_in') c.si++;
				else if (/^(ai_)?ask_made$/.test(e.Kind)) c.rq++;
				else c.ch++;
				by.set(n, c);
			}
		const names = [...by.entries()]
			.sort((a, b) => b[1].si + b[1].rq + b[1].ch - (a[1].si + a[1].rq + a[1].ch))
			.slice(0, 5)
			.map(([n, c]) => ({ n, text: [c.si && t(c.si === 1 ? 'downloads.hsum.signIn' : 'downloads.hsum.signIns', { n: c.si }), c.rq && t(c.rq === 1 ? 'downloads.hsum.request' : 'downloads.hsum.requests', { n: c.rq }), c.ch && t(c.ch === 1 ? 'downloads.hsum.change' : 'downloads.hsum.changes', { n: c.ch })].filter(Boolean).join(' · ') }));
		return { key: d.key, events: d.events, tiles, bars, names };
	});
	const hourLabel = (h: number) => new Date(2000, 0, 1, h).toLocaleTimeString(appLocale('en-US'), { hour: 'numeric' });
</script>

{#snippet line(r: HistoryRow)}
	{@const l = look(r)}
	{@const c = cover(r, l.title)}
	{@const on = !phone && picked?.key === r.key}
	<button type="button" class="sr" class:on data-key={r.key} data-testid="history-row" data-kind={r.head.Kind} data-steps={r.steps.length ? r.events.length : undefined} aria-current={on ? 'true' : undefined} aria-controls={panelOn ? panelId : undefined} aria-expanded={inPlace ? on : undefined} onclick={() => choose(r)}>
		{#if c}<span class="pz" class:square={c.square} aria-hidden="true"><Poster src={c.src} name={c.name} /></span>{:else}<span class="pz ini" aria-hidden="true">{initial(l.title)}</span>{/if}
		<span class="tx"><b data-testid="history-title"><PersonText text={l.title} /></b>{#if l.second}<small><PersonText text={l.second} /></small>{/if}</span>
		<span class="rt">{#if l.failed}<span class="fl">{l.label}</span>{/if}<time datetime={r.head.At} title={dateTime(r.head.At)}>{clock(r.head.At)}</time></span>
	</button>
{/snippet}

{#snippet quietRow(r: HistoryRow)}
	{@const l = look(r)}
	<li class="qi"><span class="tx"><b><PersonText text={l.title} /></b>{#if l.second}<small><PersonText text={l.second} /></small>{/if}</span><time datetime={r.head.At} title={dateTime(r.head.At)}>{clock(r.head.At)}</time></li>
{/snippet}

{#snippet quietLine(icon: 'user' | 'settings', text: string, rows: HistoryRow[], id: string)}
	{@const open = !!quietOpen[id]}
	<button type="button" class="sr q" class:on={open} data-testid="history-quiet" aria-expanded={open} onclick={() => (quietOpen = flip(quietOpen, id))}>
		<span class="pz ini" aria-hidden="true"><Icon name={icon} size={18} /></span>
		<span class="tx"><b>{text}</b><small>{t('downloads.hav.lastAt', { time: lastAt(rows) })}</small></span>
		<span class="chv" class:up={open} aria-hidden="true"><Icon name="chevronRight" size={18} /></span>
	</button>
	{#if open}
		<div class="xp qx" data-testid="history-quiet-list">
			{#if icon === 'user'}
				{#each byHour(rows) as [h, hr] (h)}
					{@const hid = `${id}:${h}`}
					<button type="button" class="qh" aria-expanded={!!hourOpen[hid]} onclick={() => (hourOpen = flip(hourOpen, hid))}>
						<span>{hourLabel(h)} · {t(hr.length === 1 ? 'downloads.hav.signInOne' : 'downloads.hav.signIns', { n: hr.length })}</span>
						<span class="chv" class:up={!!hourOpen[hid]} aria-hidden="true"><Icon name="chevronRight" size={16} /></span>
					</button>
					{#if hourOpen[hid]}<ul class="ql qs">{#each quietAll[hid] ? hr : hr.slice(0, QUIET_CAP) as r (r.key)}{@render quietRow(r)}{/each}</ul>{#if !quietAll[hid] && hr.length > QUIET_CAP}<button type="button" class="qh qm" onclick={() => (quietAll = { ...quietAll, [hid]: true })}>{t('downloads.hav.more', { n: hr.length - QUIET_CAP })}</button>{/if}{/if}
				{/each}
			{:else}
				<ul class="ql">{#each quietAll[id] ? rows : rows.slice(0, QUIET_CAP) as r (r.key)}{@render quietRow(r)}{/each}</ul>
				{#if !quietAll[id] && rows.length > QUIET_CAP}<button type="button" class="qh qm" onclick={() => (quietAll = { ...quietAll, [id]: true })}>{t('downloads.hav.more', { n: rows.length - QUIET_CAP })}</button>{/if}
			{/if}
		</div>
	{/if}
{/snippet}

<Frame {feed} {empty} {onall} count={false} onretry={reload} onmore={() => { feed.manual = true; void feed.load(filter, kinds, feed.next, true); }}>
	<div class="split" class:side={panelOn} data-testid="look-days">
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div class="left" bind:this={list} onkeydown={key}>
			<FailedStrip />
			{#each dayShown as d (d.key)}
				<section class="dg" aria-labelledby="day-{d.key}">
					<div class="dh">
						<h2 id="day-{d.key}">{dayLabel(d.key)}</h2>
						<small>{t(d.events === 1 ? 'downloads.hav.event' : 'downloads.hav.events', { n: d.events })}{#if d.failed}{' · '}<b>{t('downloads.hav.failed', { n: d.failed })}</b>{/if}</small>
					</div>
					<div class="card">
						{#each mainOf(d) as r (r.key)}{#if inPlace && picked?.key === r.key}<div class="xp" data-key={r.key} tabindex="-1" data-testid="history-inplace">{#key r.key}<Detail row={r} {titleById} {people} {me} {actions} oncollapse={() => void fold(r.key)} />{/key}</div>{:else}{@render line(r)}{/if}{/each}
						{#if d.ins.length}{@render quietLine('user', signText(d), d.ins, `${d.key}:ins`)}{/if}
						{#if d.quiet.length}{@render quietLine('settings', quietText(d), d.quiet, `${d.key}:quiet`)}{/if}
						{#if !more[d.key] && d.main.length > CAP}
							<button type="button" class="fold" onclick={() => (more = { ...more, [d.key]: true })}>{t('downloads.hav.more', { n: d.main.length - CAP })}</button>
						{/if}
					</div>
				</section>
			{:else}
				<div class="none" data-testid="history-no-match">
					<p class="et">{t('downloads.hdays.nothingMatches')}</p>
					{#if feed.events.length < feed.total}<p class="es">{t('downloads.hdays.showMore')}</p>{/if}
					{#if onall}<button type="button" class="elink" onclick={onall}>{t('downloads.bar.clear')}</button>{/if}
				</div>
			{/each}
			{#if hidden > 0}<button type="button" class="older" data-testid="older-days" onclick={() => (older = true)}>{t('downloads.hav.older', { n: hidden })}</button>{/if}
		</div>

		{#if panelOn}
			<aside class="pane" id={panelId} aria-label={t('downloads.hdays.details')} data-testid="look-pane">
				<div class="pn">
					{#if picked}
						{#key picked.key}<Detail row={picked} {titleById} {people} {me} {actions} />{/key}
					{:else if sum}
						<div class="ds" data-testid="history-day-summary">
							<div>
								<h3>{dayLabel(sum.key)}</h3>
								<p class="sub">{t('downloads.hsum.pick', { n: sum.events.toLocaleString(appLocale('en-US')) })}</p>
							</div>
							{#if sum.tiles.length}
								<div class="tiles">
									{#each sum.tiles as x (x.key)}<div class:w={x.warn}><small>{t('downloads.hsum.' + x.key)}</small><b>{x.n}</b></div>{/each}
								</div>
								<hr />
							{/if}
							<section aria-labelledby="hs-when">
								<h4 id="hs-when">{t('downloads.hsum.when')}</h4>
								<div class="hrs" aria-hidden="true">{#each sum.bars as b, i (i)}<i class:w={b.w} style="height:{b.h}%"></i>{/each}</div>
								<div class="hrl" aria-hidden="true"><span>{hourLabel(0)}</span><span>{hourLabel(6)}</span><span>{hourLabel(12)}</span><span>{hourLabel(18)}</span></div>
							</section>
							{#if sum.names.length}
								<hr />
								<section aria-labelledby="hs-who">
									<h4 id="hs-who">{t('downloads.hsum.who')}</h4>
									{#each sum.names as p (p.n)}<div class="li"><PersonText text={p.n} /><span>{p.text}</span></div>{/each}
								</section>
							{/if}
						</div>
					{/if}
				</div>
			</aside>
		{/if}
	</div>
</Frame>

{#if phone}<EventSheet bind:row={sheet} {titleById} {people} {me} {actions} />{/if}

<style>
	.split { display: grid; grid-template-columns: minmax(0, 1fr); align-items: start; gap: 24px; }
	.split.side { grid-template-columns: minmax(0, 1fr) 400px; }
	/* Show more (drawn by the frame under the list) sits under the list column, not across the panel. */
	.split.side ~ :global(.more) { padding-right: 424px; }
	.left { min-width: 0; display: grid; align-content: start; }
	.dh { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 10px; margin: 28px 0 12px; }
	.left > .dg:first-child > .dh, :global(.fs) + .dg > .dh { margin-top: 0; }
	.dh h2 { margin: 0; font: 700 20px/1.2 var(--font-ui); letter-spacing: -.01em; color: var(--text); }
	.dh small { color: var(--text-muted); font: 500 13px/1.2 var(--font-ui); font-variant-numeric: tabular-nums; }
	.dh b { color: var(--wait-text); font-weight: 600; }
	.card { min-width: 0; padding: 0; border-radius: var(--r-panel); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); overflow: hidden; }
	.sr { display: flex; align-items: center; gap: 14px; width: 100%; min-height: 66px; padding: 8px 20px; border: 0; background: none; color: var(--text); text-align: start; font: inherit; cursor: pointer; box-sizing: border-box; }
	.xp { background: color-mix(in srgb, var(--text) 3%, transparent); box-shadow: inset 0 .5px 0 color-mix(in srgb, var(--text) 10%, transparent); }
	.xp:focus-visible { outline: none; }
	.xp + .sr, .sr + .sr, .xp + .xp { box-shadow: inset 0 .5px 0 color-mix(in srgb, var(--text) 10%, transparent); }
	.sr:hover { background: color-mix(in srgb, var(--text) 4%, transparent); }
	.sr.on { background: color-mix(in srgb, var(--text) 7%, transparent); }
	.sr:focus-visible { outline: none; box-shadow: inset 0 0 0 2px color-mix(in srgb, var(--text) 35%, transparent); }
	.pz { flex: none; width: 36px; --poster-ratio: 2 / 3; }
	.pz.square { --poster-ratio: 1; }
	.pz :global(.poster) { border-radius: 6px; box-shadow: 0 0 0 1px var(--line); }
	.pz.ini { display: grid; place-items: center; height: 36px; border-radius: 50%; background: var(--surface-3, var(--surface-2)); color: var(--text-muted); font: 700 14px/1 var(--font-ui); }
	.tx { display: grid; gap: 3px; flex: 1; min-width: 0; }
	.tx b { min-width: 0; overflow: clip visible; text-overflow: ellipsis; white-space: nowrap; font: 600 15px/1.2 var(--font-ui); }
	.tx small { min-width: 0; overflow: clip visible; text-overflow: ellipsis; white-space: nowrap; color: var(--text-muted); font: 500 13px/1.3 var(--font-ui); }
	.rt { display: inline-flex; align-items: center; gap: 12px; flex: none; margin-inline-start: auto; }
	time { flex: none; color: var(--text-muted); font: 500 14px/1.2 var(--font-ui); font-variant-numeric: tabular-nums; white-space: nowrap; }
	.fl { display: inline-flex; align-items: center; gap: 6px; color: var(--wait-text); font: 600 13px/1 var(--font-ui); white-space: nowrap; }
	.fl::before { content: ''; width: 6px; height: 6px; border-radius: 50%; background: var(--wait); }
	.chv { display: inline-flex; flex: none; margin-inline-start: auto; color: var(--text-muted); }
	.fold { display: flex; align-items: center; justify-content: center; width: 100%; min-height: 48px; padding: 0 20px; border: 0; background: none; color: var(--text-muted); font: 600 14px/1 var(--font-ui); box-shadow: inset 0 .5px 0 color-mix(in srgb, var(--text) 10%, transparent); cursor: pointer; }
	.fold:hover { color: var(--text); }
	.fold:focus-visible, .older:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.older { justify-self: start; margin-top: 16px; padding: 0; border: 0; background: none; color: var(--accent-text); font: 600 14px/1 var(--font-ui); cursor: pointer; border-radius: var(--r-sm); }
	.none { display: flex; flex-direction: column; align-items: center; gap: 6px; padding: 40px 20px; text-align: center; border-radius: var(--r-panel); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); }
	.et { margin: 0; font: var(--t-headline); }
	.es { margin: 0; color: var(--text-muted); font: var(--t-callout); max-width: 360px; }
	.elink { display: inline-flex; align-items: center; min-height: 44px; padding: 0 4px; border: 0; background: none; color: var(--accent-text); font: var(--t-callout); font-weight: 600; cursor: pointer; border-radius: var(--r-sm); }

	/* The panel: only as tall as its facts, pinned under the top bar; a long one scrolls inside. */
	.pane { position: sticky; top: 80px; align-self: start; min-width: 0; }
	.pn { max-height: calc(100dvh - 96px); box-sizing: border-box; padding: 24px; border-radius: var(--r-panel); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); overflow-y: auto; overscroll-behavior: contain; }
	.ds { display: flex; flex-direction: column; gap: 20px; }
	.ds h3 { margin: 0; font: 700 22px/1.2 var(--font-ui); letter-spacing: -.01em; }
	.sub { margin: 4px 0 0; color: var(--text-muted); font: 500 14px/1.4 var(--font-ui); }
	.ds hr { width: 100%; height: 1px; margin: 0; border: 0; background: var(--line); }
	.ds h4 { margin: 0 0 10px; font: 700 15px/1.2 var(--font-ui); }
	.tiles { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
	.tiles > div { display: grid; gap: 6px; padding: 14px 16px; border-radius: var(--r-card); background: var(--surface-2); }
	.tiles small { color: var(--text-muted); font: 500 13px/1.2 var(--font-ui); }
	.tiles b { font: 700 24px/1 var(--font-ui); font-variant-numeric: tabular-nums; }
	.tiles .w b { color: var(--wait-text); }
	.hrs { display: flex; align-items: flex-end; gap: 3px; height: 80px; }
	.hrs i { flex: 1; min-width: 0; border-radius: 2px; background: color-mix(in srgb, var(--text) 40%, transparent); }
	.hrs i.w { background: var(--wait); }
	.hrl { display: flex; justify-content: space-between; margin-top: 6px; color: var(--text-muted); font: 500 12px/1 var(--font-ui); }
	.li { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; min-height: 32px; font: 600 14px/1.3 var(--font-ui); }
	.li span:last-child { color: var(--text-muted); font-weight: 500; text-align: end; }

	.chv.up { transform: rotate(90deg); }
	.qx { padding: 4px 20px 12px; }
	.qh { display: flex; align-items: center; justify-content: space-between; gap: 12px; width: 100%; min-height: 44px; padding: 0; border: 0; background: none; color: var(--text); font: 600 14px/1.2 var(--font-ui); text-align: start; cursor: pointer; }
	.qh + .qh, .ql + .qh { box-shadow: inset 0 .5px 0 color-mix(in srgb, var(--text) 10%, transparent); }
	.qm { justify-content: center; color: var(--text-muted); }
	.qh:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.ql { display: grid; margin: 0 0 6px; padding: 0 0 0 12px; list-style: none; }
	.qi { display: flex; align-items: center; gap: 12px; min-height: 48px; padding: 4px 0; }
	.qs { padding-left: 12px; }
	.qs .qi { min-height: 40px; padding: 2px 0; }
	.qs .qi :global(b), .qs .qi :global(small) { font: 500 13px/1.3 var(--font-ui); }
	.qs .qi time { margin-inline-start: auto; text-align: end; font-size: 13px; }
	.qi + .qi { box-shadow: inset 0 .5px 0 color-mix(in srgb, var(--text) 10%, transparent); }

	@media (max-width: 1279px) { .split.side { grid-template-columns: minmax(0, 1fr) 340px; } .split.side ~ :global(.more) { padding-right: 364px; } }
	@media (min-width: 1800px) { .split.side { grid-template-columns: minmax(0, 1fr) 440px; } .split.side ~ :global(.more) { padding-right: 464px; } }
	@media (max-width: 767px) {
		.sr { padding: 8px 16px; }
		.fold { padding-inline: 16px; }
		.qx { padding-inline: 16px; }
		.fl { font-size: 12px; }
	}
</style>
