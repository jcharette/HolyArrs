<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	// One title's History as the page's sections: a failure card on top (the same shape as the Library status card), then one card per day. Today and Yesterday are open, older days wait behind one button. Routine work stays out and repeats are grouped. A row opens the full History for the title.
	import { goto } from '$app/navigation';
	import PersonText from '#lib/ui/PersonText.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import StatusCard from '#lib/ui/StatusCard.svelte';
	import PillButton from '#lib/ui/PillButton.svelte';
	import { serverWords } from '#lib/core/i18n/server-words.ts';
	import { groupDownloads, isRoutine, rowStep } from './index.ts';
	import { byWhom, clock, dayKey, dayLabel } from './history-kinds.ts';
	import { rowText } from './history-lines.ts';
	import { partOf, rowExtra } from './history-search.ts';
	import type { HistoryRow } from './history.ts';
	import { date, dateTime } from '#lib/core/format.ts';
	import { to } from '#lib/core/paths.ts';
	import type { EventRecord, TitleView } from '#lib/core/types.ts';

	let { events, title }: { events: EventRecord[]; title: Pick<TitleView, 'id' | 'kind'> & Partial<Pick<TitleView, 'added_at' | 'why_added'>> } = $props();

	// Routine work stays out of the title page; the full History shows it all.
	const rows = $derived(groupDownloads(events.filter((e) => !isRoutine(e.Kind))));
	const failed = $derived(rows.filter((r) => rowStep(r).failed));
	const who = (e: EventRecord) => {
		const n = byWhom(e);
		return e.Actor?.kind === 'user' && n !== 'A person' ? n : '';
	};
	const ctx = $derived({ titles: new Map([[title.id, title as TitleView]]), hideTitle: true });
	const detail = (r: HistoryRow) => {
		const w = rowText(r, ctx);
		const s = rowStep(r, w.tag.word);
		return serverWords([partOf(r), rowExtra(r, s, who, w.line)].filter(Boolean).join(' · '));
	};
	// One group per local day, newest first as the events come.
	const days = $derived.by(() => {
		const out: { key: string; rows: HistoryRow[] }[] = [];
		for (const r of rows) {
			const k = dayKey(r.head.At);
			const d = out[out.length - 1];
			if (d && d.key === k) d.rows.push(r);
			else out.push({ key: k, rows: [r] });
		}
		return out;
	});
	// Today and Yesterday stay open; older days fold behind one button.
	const OPEN = 2;
	let older = $state(false);
	const dayShown = $derived(older ? days : days.slice(0, OPEN));
	const hidden = $derived(days.length - dayShown.length);
	const reason = $derived(failed.length ? detail(failed[0]) : '');
	const addedHow = $derived(
		title.why_added === 'list' ? t('ui.historyTimeline.addedList') : title.why_added === 'import' ? t('ui.historyTimeline.addedImport') : title.why_added === 'ask' ? t('ui.historyTimeline.addedAsk') : t('ui.historyTimeline.addedByApp')
	);
	// The fix lives on the Library tab (search again, choose a release); a full load lands on that tab.
	const fix = () => location.assign(to(`/library/${title.id}?tab=library`));
</script>

<div class="timeline" data-testid="title-history">
	{#if failed.length}
		<div class="warnwrap" data-testid="history-failed">
			<StatusCard kind="failed" title={[failed.length > 1 ? t('ui.historyTimeline.failedMany', { n: failed.length }) : t('ui.historyTimeline.failedOne'), reason].filter(Boolean).join(' · ')}>
				{#snippet actions()}<PillButton primary icon="settings" onclick={fix}>{t('ui.historyTimeline.fix')}</PillButton>{/snippet}
			</StatusCard>
		</div>
	{/if}
	{#each dayShown as d (d.key)}
		<h3 class="dh">{dayLabel(d.key)}</h3>
		<div class="card">
			{#each d.rows as r (r.key)}
				{@const s = rowStep(r)}
				{@const x = detail(r)}
				<button type="button" class="sr" class:bad={s.failed} data-testid="history-row" data-kind={r.head.Kind} onclick={() => goto(to(`/downloads/history?title=${title.id}`))}>
					<span class="ic"><Icon name={s.icon} size={18} /></span>
					<span class="tx"><b>{s.label}</b>{#if x}<small><PersonText text={x} /></small>{/if}</span>
					<time datetime={r.head.At} title={dateTime(r.head.At)}>{clock(r.head.At)}</time>
				</button>
			{/each}
		</div>
	{:else}
		<div class="card">
			<div class="sr static">
				<span class="ic"><Icon name="plus" size={18} /></span>
				<span class="tx"><b>{addedHow}{#if title.added_at}{' · '}{date(title.added_at)}{/if}</b><small>{t('ui.historyTimeline.nextStep')}</small></span>
			</div>
		</div>
	{/each}
	{#if hidden > 0}<button type="button" class="more" data-testid="older-days" onclick={() => (older = true)}>{t('ui.historyTimeline.olderDays', { n: hidden })}</button>{/if}
</div>

<style>
	.timeline { display: grid; align-content: start; min-width: 0; }
	.warnwrap :global(.status.failed) { background: color-mix(in srgb, var(--wait) 8%, var(--surface-1)); }
	.warnwrap :global(.dot.failed) { background: var(--wait); }
	.warnwrap :global(.sub) { color: var(--wait-text); }
	.dh { margin: 28px 0 12px; font: 700 20px/1.2 var(--font-ui); letter-spacing: -.01em; color: var(--text); }
	.warnwrap + .dh, .timeline > .dh:first-child { margin-top: 28px; }
	.timeline > .dh:first-child { margin-top: 0; }
	.card { min-width: 0; padding: 0; border-radius: var(--r-panel); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); overflow: hidden; }
	.sr { display: flex; align-items: center; gap: 12px; width: 100%; min-height: 66px; padding: 12px 20px; border: 0; background: none; color: var(--text); text-align: start; font: inherit; cursor: pointer; box-sizing: border-box; }
	.sr + .sr { box-shadow: inset 0 .5px 0 color-mix(in srgb, var(--text) 10%, transparent); }
	.sr:hover { background: color-mix(in srgb, var(--text) 4%, transparent); }
	.sr.static { cursor: default; }
	.sr.static:hover { background: none; }
	.sr:focus-visible { outline: none; box-shadow: inset 0 0 0 2px color-mix(in srgb, var(--text) 35%, transparent); }
	.ic { display: inline-flex; flex: none; color: var(--text-muted); }
	.tx { display: grid; gap: 3px; flex: 1; min-width: 0; }
	b { font: 600 15px/1.2 var(--font-ui); }
	small { color: var(--text-muted); font: 500 13px/1.3 var(--font-ui); min-width: 0; overflow: clip visible; text-overflow: ellipsis; white-space: nowrap; }
	time { flex: none; margin-inline-start: auto; color: var(--text-muted); font: 500 14px/1.2 var(--font-ui); font-variant-numeric: tabular-nums; white-space: nowrap; }
	.sr.bad .ic, .sr.bad b, .sr.bad small { color: var(--wait-text); }
	.sr.bad small { opacity: .85; }
	.more { justify-self: start; margin-top: 16px; padding: 0; border: 0; background: none; color: var(--accent-text); font: 600 14px/1 var(--font-ui); cursor: pointer; }
</style>
