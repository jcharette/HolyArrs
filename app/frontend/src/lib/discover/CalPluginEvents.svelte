<script lang="ts">
	import { appLocale } from '#lib/core/i18n/i18n.svelte.ts';
	import Badge from '#lib/ui/Badge.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { cardLink, type PluginCalendarEvent } from '#lib/ui/plugin-cards.ts';

	let { events }: { events: PluginCalendarEvent[] } = $props();

	function displayTime(ev: PluginCalendarEvent): string {
		if (ev.at) {
			const d = new Date(ev.at);
			if (!Number.isNaN(d.getTime())) {
				return d.toLocaleTimeString(appLocale(), { hour: 'numeric', minute: '2-digit' });
			}
		}
		return ev.time ?? '';
	}
</script>

{#if events.length}
	<ul class="pe-list" data-testid="cal-plugin-events">
		{#each events as ev, i (`${ev.plugin}-${ev.date}-${ev.title}-${i}`)}
			{@const link = cardLink(ev.link)}
			{@const when = displayTime(ev)}
			<li class="pe-row">
				{#if when}<span class="pe-time">{when}</span>{/if}
				{#if ev.badge}<span class="pe-badge"><Badge label={ev.badge} /></span>{/if}
				<span class="pe-main">
					{#if link}
						{#if link.external}
							<a href={link.href} target="_blank" rel="noopener noreferrer" dir="auto">{ev.title} <Icon name="arrowUpRight" size={12} /></a>
						{:else}
							<a href={link.href} dir="auto">{ev.title}</a>
						{/if}
					{:else}
						<span class="pe-title" dir="auto">{ev.title}</span>
					{/if}
					{#if ev.sub}<span class="pe-sub" dir="auto">{ev.sub}</span>{/if}
				</span>
			</li>
		{/each}
	</ul>
{/if}

<style>
	.pe-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; width: 100%; min-width: 0; }
	.pe-row { display: flex; align-items: center; gap: 6px 12px; flex-wrap: wrap; padding: 9px 12px; border-radius: var(--r-btn); background: var(--surface-1); border: 1px solid var(--line); min-width: 0; transition: background var(--dur-fast) var(--ease-out); }
	.pe-row:hover { background: var(--surface-2); }
	.pe-time { flex: none; min-width: 68px; font: var(--t-footnote); font-weight: 600; font-variant-numeric: tabular-nums; color: var(--text-muted); white-space: nowrap; }
	.pe-badge { flex: none; display: inline-flex; }
	.pe-main { display: flex; flex-direction: column; gap: 1px; min-width: 140px; flex: 1; }
	.pe-title, .pe-main a { color: var(--text); font: var(--t-callout); font-weight: 600; overflow-wrap: anywhere; }
	.pe-main a { text-decoration: none; border-radius: var(--r-sm); }
	.pe-main a:hover { text-decoration: underline; text-underline-offset: 2px; }
	.pe-main a:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.pe-sub { font: var(--t-footnote); color: var(--text-muted); overflow-wrap: anywhere; }
	@media (max-width: 640px) { .pe-time { min-width: 0; } }
</style>
