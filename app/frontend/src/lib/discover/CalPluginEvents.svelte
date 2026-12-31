<script lang="ts">
	import Badge from '#lib/ui/Badge.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { cardLink, type PluginCalendarEvent } from '#lib/ui/plugin-cards.ts';

	let { events }: { events: PluginCalendarEvent[] } = $props();
</script>

{#if events.length}
	<ul class="pe-list" data-testid="cal-plugin-events">
		{#each events as ev, i (`${ev.plugin}-${ev.date}-${ev.title}-${i}`)}
			{@const link = cardLink(ev.link)}
			<li class="pe-row">
				{#if ev.time}<span class="pe-time">{ev.time}</span>{/if}
				{#if ev.badge}<Badge label={ev.badge} />{/if}
				<span class="pe-main">
					{#if link}
						{#if link.external}
							<a href={link.href} target="_blank" rel="noopener noreferrer" dir="auto">{ev.title} <Icon name="arrowUpRight" size={12} /></a>
						{:else}
							<a href={link.href} dir="auto">{ev.title}</a>
						{/if}
					{:else}
						<span dir="auto">{ev.title}</span>
					{/if}
					{#if ev.sub}<span class="pe-sub" dir="auto">{ev.sub}</span>{/if}
				</span>
			</li>
		{/each}
	</ul>
{/if}

<style>
	.pe-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
	.pe-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; padding: 8px 10px; border-radius: var(--r-btn); background: var(--surface-2); border: 1px solid var(--line); min-width: 0; }
	.pe-time { font: var(--t-footnote); font-weight: 600; font-variant-numeric: tabular-nums; color: var(--text-muted); white-space: nowrap; }
	.pe-main { display: flex; flex-direction: column; min-width: 0; flex: 1; }
	.pe-main a { color: var(--text); text-decoration: none; font: var(--t-callout); font-weight: 600; overflow-wrap: anywhere; }
	.pe-main a:hover { text-decoration: underline; text-underline-offset: 2px; }
	.pe-sub { font: var(--t-footnote); color: var(--text-muted); overflow-wrap: anywhere; }
</style>
