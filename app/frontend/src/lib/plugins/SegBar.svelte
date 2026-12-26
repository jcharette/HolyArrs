<!-- One joined row of filter buttons (the Languages tab's Status/Region look), used for the Plugins and Themes categories.
     Always one line: it shows as many buttons as fit and puts the rest behind "+N more"; very narrow, it becomes one dropdown.
     The .addon-seg look is global so AddOnHub's own segment groups share it. -->
<script lang="ts" generics="V extends string">
	import { tick, untrack } from 'svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import Menu from '#lib/ui/Menu.svelte';
	import './seg.css';

	let { label, options, value = $bindable(), testid }: { label: string; options: { id: V; label: string }[]; value?: V; testid?: string } = $props();

	let box = $state<HTMLElement>();
	let count = $state(Infinity);
	let compact = $state(false);
	const front = $derived(options.length > count ? options.slice(0, Math.max(1, count)) : options);
	const rest = $derived(options.slice(front.length));

	async function fit() {
		if (!box) return;
		compact = false;
		count = Infinity;
		await tick();
		const seg = box.querySelector<HTMLElement>('.addon-seg');
		if (!seg) return;
		const room = box.clientWidth - 4;
		if (seg.scrollWidth <= room) return;
		// Drop buttons from the end until the row and its "+N more" fit.
		for (let n = options.length - 1; n >= 2; n--) {
			count = n;
			await tick();
			if (seg.scrollWidth <= room) return;
		}
		compact = true;
	}

	// New words (another language) need a fresh measure; a picked category only renames "+N more", so only drop further
	// (a full refit would remove the menu or dropdown holding focus).
	const words = $derived(options.map((o) => o.label).join());
	$effect(() => {
		void words;
		untrack(fit);
	});
	$effect(() => {
		void value;
		untrack(shrink);
	});
	async function shrink() {
		await tick();
		const seg = box?.querySelector<HTMLElement>('.addon-seg');
		while (seg && seg.scrollWidth > box!.clientWidth - 4) {
			if (front.length <= 2) return void (compact = true);
			count = front.length - 1;
			await tick();
		}
	}

	$effect(() => {
		if (!box) return;
		void options.length;
		let w = -1;
		const ro = new ResizeObserver(() => {
			if (box!.clientWidth === w) return;
			w = box!.clientWidth;
			fit();
		});
		ro.observe(box);
		return () => ro.disconnect();
	});
</script>

<div class="segbar" bind:this={box} data-testid={testid}>
	<span class="dlabel" aria-hidden="true">{label}</span>
	{#if compact}
		<span class="spick"><select aria-label={label} bind:value>{#each options as o (o.id)}<option value={o.id}>{o.label}</option>{/each}</select></span>
	{:else}
		<span class="addon-seg" role="group" aria-label={label}>
			{#each front as o (o.id)}<button type="button" class:on={value === o.id} aria-pressed={value === o.id} onclick={() => (value = o.id)}>{o.label}</button>{/each}
			{#if rest.length}<span class="smore" class:on={rest.some((o) => o.id === value)}><Menu {label} variant="button" align="end" width={220} text={rest.find((o) => o.id === value)?.label ?? t('plugins.languageMore', { n: rest.length })} items={rest.map((o) => ({ label: o.label, checked: value === o.id, onselect: () => (value = o.id) }))} /></span>{/if}
		</span>
	{/if}
</div>

<style>
	.segbar { grid-column: 1 / -1; display: flex; flex-direction: column; align-items: flex-start; gap: 4px; min-width: 0; margin-top: -2px; padding: 2px 1px; overflow: hidden; }
	.segbar > .addon-seg { flex: none; }
	.dlabel { flex: none; color: var(--text-muted); font: 600 11px/1.2 var(--font-ui); letter-spacing: 0.06em; text-transform: uppercase; }
	.spick { width: 100%; min-width: 0; }
	.spick select { width: 100%; height: 36px; padding: 0 26px 0 10px; border: 0; border-radius: var(--r-btn); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); color: var(--text); font: inherit; font-size: 13px; text-overflow: ellipsis; cursor: pointer; }
	.spick select:focus-visible { outline: 2px solid color-mix(in srgb, var(--text, #fff) 35%, transparent); outline-offset: -2px; }
</style>
