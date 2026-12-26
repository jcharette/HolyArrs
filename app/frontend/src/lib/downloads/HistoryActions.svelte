<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	// Detail actions for a history row: "Find another" for rows about a release (blocks it, then searches its Slot again), then links to the Import plan and the title.
	// A removal the Downloader refused waits for the person: remove it again keeping its files, or cancel it.
	import Button from '#lib/ui/Button.svelte';
	import { titleHref } from './history-kinds.ts';
	import { canFind, findTarget, qualityOf, rowLinks, rowStep } from './history-search.ts';
	import type { HistoryRow } from './history.ts';
	import { tick } from 'svelte';
	import { toasts } from '../core/toasts.svelte.ts';
	import { api, message } from '../core/api.ts';
	import { serverWords } from '../core/i18n/server-words.ts';
	import { to } from '../core/paths.ts';
	import type { TitleView } from '../core/types.ts';

	let { row, titleById }: { row: HistoryRow; titleById: Map<number, TitleView> } = $props();
	const find = $derived(canFind(row));
	const failed = $derived(rowStep(row).failed);
	// A search nobody answered has no release to block: it is searched again as it stands.
	const again = $derived(failed && !find && row.events.some((e) => e.Kind === 'search_failed') && (row.head.TitleID ?? 0) > 0);
	// On a failed download this finds another; on one that came in it replaces it.
	const findWord = $derived(rowStep(row).failed ? t('downloads.ha.findAnother') : t('downloads.ha.replace'));
	const links = $derived(rowLinks(row, titleHref(row.head.TitleID, titleById)));
	const refused = $derived(row.head.Kind === 'download_not_removed' && row.head.Data?.removal_refused === true ? (row.head.DownloadID ?? 0) : 0);
	let settled = $state(false);

	let asking = $state(false);
	let busy = $state(false);
	let box = $state<HTMLDivElement>();
	let opener = $state<HTMLDivElement>();
	$effect(() => {
		void row.key;
		asking = false;
		settled = false;
	});
	async function settle(cancel: boolean) {
		busy = true;
		try {
			if (cancel) {
				await api.post(`/downloads/${refused}/cancel-removal`);
				toasts.push(t('downloads.ha.removalCancelled'), 'ok');
			} else {
				const res = await api.post<{ client_note?: string }>(`/downloads/${refused}/remove`, { delete_files: false });
				if (res?.client_note) {
					toasts.push(t('downloads.ha.removalFailed'), 'fail', { body: serverWords(res.client_note) });
					return;
				}
				toasts.push(t('downloads.hl.removedDl'), 'ok');
			}
			settled = true;
		} catch (e) {
			toasts.push(t('downloads.ha.removalFailed'), 'fail', { body: message(e) });
		} finally {
			busy = false;
		}
	}
	async function ask() {
		asking = true;
		await tick();
		box?.querySelector<HTMLButtonElement>('[data-testid="history-find-confirm"]')?.focus();
	}
	async function confirm() {
		const target = findTarget(row);
		if (!target) {
			toasts.push(t('downloads.ha.notFound'), 'fail');
			return;
		}
		busy = true;
		try {
			const slot = target.slotId > 0 ? { slot_id: target.slotId } : undefined;
			await api.post(`/releases/${target.releaseId}/turn-down`, slot);
			await api.post(`/titles/${target.titleId}/search`, slot);
			toasts.push(t('downloads.ha.turnedDown'), 'ok', { body: t('downloads.ha.searchingAgain') });
			await stop();
		} catch (e) {
			toasts.push(t('downloads.ha.turnDownFailed'), 'fail', { body: message(e) });
		} finally {
			busy = false;
		}
	}
	async function searchAgain() {
		busy = true;
		try {
			const slot = row.head.SlotID ? { slot_id: row.head.SlotID } : undefined;
			await api.post(`/titles/${row.head.TitleID}/search`, slot);
			toasts.push(t('downloads.ha.searchingAgain'), 'ok');
		} catch (e) {
			toasts.push(t('downloads.ha.searchFailed'), 'fail', { body: message(e) });
		} finally {
			busy = false;
		}
	}
	async function stop() {
		asking = false;
		await tick();
		opener?.querySelector<HTMLElement>('[data-testid="history-find"]')?.focus();
	}
</script>

{#snippet findBtn(variant: 'primary' | 'secondary' | 'plain')}
	{#if find && asking}
		<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
		<div class="ask" role="group" aria-label={t('downloads.ha.findAnotherLabel')} bind:this={box} onkeydown={(ev) => ev.key === 'Escape' && (ev.stopPropagation(), stop())}>
			<p>{t('downloads.ha.ask', { quality: qualityOf(row) || t('downloads.ha.sameQuality') })}</p>
			<div class="btns">
				<Button variant="primary" data-testid="history-find-confirm" disabled={busy} busy={busy} onclick={confirm}>{t('downloads.ha.blockSearch')}</Button>
				<Button variant="plain" data-testid="history-find-cancel" onclick={() => stop()}>{t('downloads.sel.cancel')}</Button>
			</div>
		</div>
	{:else if find}
		<Button {variant} icon="refresh" data-testid="history-find" onclick={ask}>{findWord}</Button>
	{/if}
{/snippet}

{#if find || again || links.length || (refused && !settled)}
<div class="da" data-testid="history-acts" bind:this={opener}>
	{#if refused && !settled}
		<Button variant="secondary" data-testid="history-removal-keep" disabled={busy} onclick={() => settle(false)}>{t('downloads.ss.removeKeep')}</Button>
		<Button variant="plain" data-testid="history-removal-cancel" disabled={busy} onclick={() => settle(true)}>{t('downloads.ha.cancelRemoval')}</Button>
	{/if}
	{#if again}<Button variant="primary" icon="refresh" data-testid="history-search-again" disabled={busy} busy={busy} onclick={searchAgain}>{t('downloads.ha.searchAgain')}</Button>{/if}
	{#if failed}{@render findBtn('primary')}{/if}
	{#each links as l, i (l.key)}<Button variant={!failed && i === 0 ? 'primary' : 'secondary'} href={to(l.href)} iconAfter="chevronRight" data-testid="history-go-{l.key}">{l.label}</Button>{/each}
	{#if !failed}{@render findBtn(links.length ? 'plain' : 'primary')}{/if}
</div>
{/if}

<style>
	.da { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; width: 100%; min-width: 0; }
	.da > :global(.ui-btn) { flex: 0 0 auto; width: auto; min-width: 0; min-height: 36px; border-radius: var(--r-btn); max-width: 100%; }
	/* The main action is the plain light button, never the red one. */
	.da :global(.ui-btn.primary), .ask :global(.ui-btn.primary) { background: var(--text); color: var(--bg); }
	.da :global(.ui-btn.primary:hover:not(:disabled)), .ask :global(.ui-btn.primary:hover:not(:disabled)) { background: color-mix(in srgb, var(--text) 85%, var(--bg)); }
	.da > :global(.ui-btn span) { min-width: 0; overflow: clip visible; text-overflow: ellipsis; }
	.btns { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
	.ask { flex: 1 0 100%; display: flex; flex-direction: column; gap: 10px; padding: 12px; border-radius: var(--r-card); background: var(--well, var(--surface-2)); box-shadow: inset 0 0 0 1px var(--line); }
	.ask p { margin: 0; font: var(--t-subhead); color: var(--text); overflow-wrap: anywhere; }
	.ask :global(.ui-btn) { border-radius: var(--r-btn); }
	@media (pointer: coarse) { .da :global(.ui-btn) { min-height: 44px; } }
</style>
