<script lang="ts">
	import BrandMark from '#lib/ui/BrandMark.svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import IconButton from '#lib/ui/IconButton.svelte';
	import SidebarItem from './SidebarItem.svelte';
	import type { NavItem, NavSection } from './nav.ts';
	import type { Snippet } from 'svelte';
	import { reducedMotion } from '#lib/core/motion.ts';
	import { warmCancel, warmHover, warmNow } from '#lib/discover/index.ts';

	// The sidebar: brand, sections and account footer. One selected fill slides between rows.
	let {
		id = 'sidebar',
		sections,
		collapsed,
		overlay = false,
		currentHref,
		link,
		brandHref,
		markSrc,
		ontoggle,
		onpick,
		toggle = $bindable(),
		footer,
		dotPanel,
		accordion = false
	}: {
		id?: string;
		sections: NavSection[];
		/** Icons only (72px). */
		collapsed: boolean;
		/** Shown over the content (tablet). */
		overlay?: boolean;
		currentHref: string | null;
		/** Turns an app path into a link (base path). */
		link: (href: string) => string;
		brandHref: string;
		markSrc: string;
		ontoggle: () => void;
		onpick?: () => void;
		toggle?: HTMLElement;
		footer?: Snippet;
		/** The list a row's red dot opens. */
		dotPanel?: Snippet<[() => void]>;
		/** Settings: small section headings with every page shown under them, in tighter rows. */
		accordion?: boolean;
	} = $props();

	let list = $state<HTMLElement>();
	let pill = $state<{ top: number; height: number; on: boolean; still: boolean }>({ top: 0, height: 0, on: false, still: true });

	// Move the selected fill to the current row after each change. While the menu folds or opens, the section headings ease to their
	// new height and the rows glide with them, so the fill rides along frame by frame (no slide of its own) until the fold settles.
	let wasCollapsed: boolean | undefined;
	$effect(() => {
		void currentHref;
		void sections;
		if (!list) return;
		const folding = wasCollapsed !== undefined && wasCollapsed !== collapsed;
		wasCollapsed = collapsed;
		const until = performance.now() + (folding && aside ? (parseFloat(getComputedStyle(aside).transitionDuration) || 0) * 1000 + 120 : 0);
		let raf = 0;
		const place = () => {
			const row = list?.querySelector<HTMLElement>('[aria-current="page"]');
			if (!row || !list) return void (pill = { ...pill, on: false });
			const first = !pill.on;
			// Measure against the list: the row's own offsetTop is relative to its positioned <li>, which is always 0.
			const top = row.getBoundingClientRect().top - list.getBoundingClientRect().top;
			pill = { top, height: row.offsetHeight, on: true, still: first || folding };
			if (folding && performance.now() < until) raf = requestAnimationFrame(place);
		};
		raf = requestAnimationFrame(place);
		return () => cancelAnimationFrame(raf);
	});
	// Pieces that change place between the two widths (the bell beside or under your picture) glide from where they were.
	let aside = $state<HTMLElement>();
	let glideFrom = new Map<Element, DOMRect>();
	$effect.pre(() => {
		void collapsed;
		if (!aside) return;
		glideFrom = new Map([...aside.querySelectorAll('[data-glide]')].map((el) => [el, el.getBoundingClientRect()]));
	});
	$effect(() => {
		void collapsed;
		if (!aside) return;
		const css = getComputedStyle(aside);
		const ms = (parseFloat(css.transitionDuration) || 0) * 1000;
		for (const el of aside.querySelectorAll<HTMLElement>('[data-glide]')) {
			const from = glideFrom.get(el);
			el.getAnimations().forEach((a) => a.id === 'glide' && a.cancel());
			if (!from || ms <= 1 || reducedMotion()) continue;
			const to = el.getBoundingClientRect();
			const dx = from.left - to.left, dy = from.top - to.top;
			if (Math.abs(dx) + Math.abs(dy) < 1) continue;
			el.animate([{ translate: `${dx}px ${dy}px` }, { translate: '0 0' }], { duration: ms, easing: css.transitionTimingFunction.split(/,(?![^(]*\))/)[0].trim() || 'ease-out', id: 'glide' });
		}
	});
	// Fade the bottom edge while more rows sit below, so a row never looks cut in half.
	let scroller = $state<HTMLElement>();
	let more = $state(false);
	const edge = () => { if (scroller) more = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight > 1; };
	$effect(() => {
		if (!scroller || !list) return;
		const ro = new ResizeObserver(edge);
		ro.observe(scroller);
		ro.observe(list);
		return () => ro.disconnect();
	});
	const key = (s: NavSection, i: NavItem) => `${s.id}:${i.href}:${i.label}`;
</script>

<aside bind:this={aside} {id} class="ui-sidebar" class:collapsed class:overlay aria-label={t('frame.sidebar.label')}>
	<div class="top">
		<a class="brand" href={brandHref} aria-label={t('frame.sidebar.home')} onclick={onpick}>
			<BrandMark size={28} at="sidebar" /><span class="word">HolyArrs</span>
		</a>
		<span class="tog">
			<IconButton bind:node={toggle} icon="sidebar" label={collapsed ? t('frame.sidebar.show') : t('frame.sidebar.hide')} aria-expanded={!collapsed} aria-controls={id} tipSide={collapsed ? 'right' : 'below'} onclick={ontoggle} />
		</span>
	</div>
	<nav aria-label={t('frame.tabs.main')} class="scroll" class:more bind:this={scroller} onscroll={edge}>
		<div class="list" bind:this={list}>
			<span class="pill" class:on={pill.on} class:still={pill.still} style="transform: translateY({pill.top}px); height: {pill.height}px" aria-hidden="true"></span>
			{#each sections as s (s.id)}
				<div class="section" class:acc={accordion}>
					{#if accordion}
						<div class="acc-row" id="{id}-sec-{s.id}" title={collapsed ? (s.label ?? undefined) : undefined} data-testid="settings-menu-section">
							<span class="label">{s.label}</span>
							{#if s.items.some((i) => i.dot)}<span class="flag" aria-hidden="true"></span>{/if}
						</div>
					{:else if s.label}<div class="sec" id="{id}-sec-{s.id}"><span class="t">{s.label}</span><span class="div" aria-hidden="true"></span></div>{/if}
					<ul id="{id}-list-{s.id}" class:sub={accordion} aria-labelledby={s.label ? `${id}-sec-${s.id}` : undefined}>
						{#each s.items as item (key(s, item))}
							<li onpointerenter={() => warmHover(item.href)} onpointerleave={warmCancel} onpointerdown={() => warmNow(item.href)}>
								<SidebarItem href={link(item.href)} label={item.label} icon={item.icon} current={currentHref === item.href} {collapsed} badge={item.badge} badgeLabel={item.badgeLabel} ring={item.ring} dot={item.dot} {dotPanel} badgeTestid={item.href === '/downloads' ? 'nav-decide' : undefined} onclick={onpick} />
							</li>
						{/each}
					</ul>
				</div>
			{/each}
		</div>
	</nav>
	{#if footer}<div class="foot">{@render footer()}</div>{/if}
</aside>

<style>
	.ui-sidebar {
		--w: var(--sidebar-expanded);
		position: fixed; z-index: 40; inset-block: 0; inset-inline: 0 auto; width: var(--w); display: flex; flex-direction: column;
		padding: 10px 10px 10px; background: var(--sidebar-bg); border-inline-end: 1px solid var(--line);
		-webkit-backdrop-filter: saturate(180%) blur(20px); backdrop-filter: saturate(180%) blur(20px);
		/* Folding and opening is one move: the width, the content beside it (AppShell), the frosted frame and the section headings all
		   start on the same frame with the same duration and curve. Icons and the logo stay put at the left; only words fade.
		   Opening: the words fade in a beat later, once there is room for them. Folding: they fade out quickly, at once. */
		transition: width var(--dur-fold, var(--dur)) var(--ease-fold, var(--ease-out)), box-shadow var(--dur-fold, var(--dur)) var(--ease-fold, var(--ease-out));
		--label-delay: calc(var(--dur-fold, var(--dur)) * 0.3);
		--label-dur: var(--dur-fast);
	}
	.ui-sidebar.collapsed {
		--w: var(--sidebar-collapsed);
		--label-delay: 0ms;
		--label-dur: calc(var(--dur-fold, var(--dur)) * 0.4);
	}
	@supports not (backdrop-filter: blur(1px)) { .ui-sidebar { background: var(--sidebar-solid); } }
	.overlay { box-shadow: var(--shadow-modal); background: var(--sidebar-solid); }
	/* The logo sits where the row icons line up (centre 34px) in both widths, so it never moves; the toggle rides the right edge. */
	.top { position: relative; display: flex; align-items: center; gap: 6px; min-height: 44px; padding: 0 2px 0 10px; margin-bottom: 6px; }
	.brand { display: flex; align-items: center; gap: 10px; min-width: 0; height: 40px; border-radius: calc(8px * var(--radius-scale, 1)); font: var(--t-headline); font-size: 17px; letter-spacing: -0.02em; white-space: nowrap; overflow: hidden; }
	.brand :global(.brand-mark) { flex: none; }
	.brand:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.word { transition: opacity var(--label-dur) var(--ease-out) var(--label-delay); }
	.collapsed .word { opacity: 0; }
	.tog :global(.ui-ibtn.ui-ibtn) { border-radius: var(--r-btn); }
	.tog { position: absolute; inset-inline-end: 2px; top: 50%; translate: 0 -50%; transition: opacity var(--label-dur) var(--ease-out) var(--label-delay), visibility 0s linear 0s; }
	/* Folded: the top bar has its own toggle; this one fades out and stops taking clicks once it is gone. */
	.collapsed .tog { opacity: 0; visibility: hidden; transition: opacity var(--label-dur) var(--ease-out), visibility 0s linear var(--label-dur); }
	.scroll { flex: 1; min-height: 0; overflow-y: auto; overflow-x: hidden; margin: 0 -4px; padding: 0 4px; scrollbar-width: thin; }
	.list { position: relative; }
	.pill { position: absolute; z-index: 0; left: 0; right: 0; top: 0; border-radius: calc(9px * var(--radius-scale, 1)); background: var(--surface-3); opacity: 0; transition: transform var(--dur) var(--ease-spring), height var(--dur) var(--ease-spring), opacity var(--dur-fast) var(--ease-out); }
	.pill.on { opacity: 1; }
	.pill.still { transition: opacity var(--dur-fast) var(--ease-out); }
	.section + .section { margin-top: 14px; }
	.sec { height: 26px; padding: 6px 12px 0; color: var(--text-muted); font: 600 12px/1.3 var(--font-ui); white-space: nowrap; overflow: hidden; position: relative; transition: height var(--dur-fold, var(--dur)) var(--ease-fold, var(--ease-out)), padding-top var(--dur-fold, var(--dur)) var(--ease-fold, var(--ease-out)); }
	.section + .section { transition: margin-top var(--dur-fold, var(--dur)) var(--ease-fold, var(--ease-out)); }
	.sec .t { display: block; padding-top: .2em; margin-top: -.2em; overflow: hidden; text-overflow: ellipsis; transition: opacity var(--label-dur) var(--ease-out) var(--label-delay); }
	.collapsed .sec .t { opacity: 0; }
	.div { position: absolute; left: 14px; right: 14px; top: 13px; height: 1px; background: var(--line-strong); opacity: 0; transition: opacity var(--label-dur) var(--ease-out), top var(--dur-fold, var(--dur)) var(--ease-fold, var(--ease-out)); }
	.collapsed .div { opacity: 1; }
	.collapsed .section + .section { margin-top: 2px; }
	/* Icons only: a thin divider instead of a heading, so every row fits on a laptop screen. */
	.collapsed .sec { height: 14px; padding-top: 0; }
	.collapsed .div { top: 7px; }
	.scroll.more { -webkit-mask-image: linear-gradient(to bottom, #000 calc(100% - 56px), transparent); mask-image: linear-gradient(to bottom, #000 calc(100% - 56px), transparent); }
	/* Short windows: a scrollbar that always shows, so a cut-off menu reads as scrollable. */
	@media (max-height: 800px) { .scroll.more { scrollbar-width: thin; scrollbar-color: var(--text-muted) transparent; } }
	ul { display: flex; flex-direction: column; gap: 2px; }
	li { position: relative; }
	/* Settings: every section open, a small heading with its icon, pages in tighter rows; the menu scrolls on its own when the window is short. */
	.acc + .acc { margin-top: 16px; transition: margin-top var(--dur-fold, var(--dur)) var(--ease-fold, var(--ease-out)), padding-top var(--dur-fold, var(--dur)) var(--ease-fold, var(--ease-out)); }
	.acc-row { position: relative; display: flex; align-items: center; gap: 8px; height: 18px; margin-bottom: 4px; padding: 0 10px 0 12px; color: var(--text-muted); font: 600 12px/1.2 var(--font-ui); white-space: nowrap; transition: height var(--dur-fold, var(--dur)) var(--ease-fold, var(--ease-out)); }
	.acc-row .label { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; transition: opacity var(--label-dur) var(--ease-out) var(--label-delay); }
	.acc-row .flag { flex: none; width: 7px; height: 7px; border-radius: 50%; background: var(--fail); }
	/* Folded: the group name row takes no room, so each line sits halfway between its two groups. */
	.collapsed .acc-row { justify-content: center; padding: 0; height: 0; overflow: hidden; }
	/* Folded: the heading word leaves the row (so the flag centres) but stays where it was while it fades. */
	.collapsed .acc-row .label { position: absolute; inset-inline: 12px 0; opacity: 0; text-overflow: clip; }
	.collapsed .acc + .acc { margin-top: 11px; border-top: 1px solid var(--line-strong); padding-top: 6px; }
	ul.sub { gap: 0; }
	ul.sub :global(.ui-sbi) { min-height: 28px; font-size: 14px; font-weight: 400; }
	ul.sub :global(.ui-sbi.current) { font-weight: 500; }
	@media (pointer: coarse) { ul.sub :global(.ui-sbi) { min-height: 44px; } }
	.foot { margin-top: 8px; padding-top: 8px; border-top: 1px solid var(--line); }
	/* Short windows (1366x768 and below, phones sideways): tighter rows so more of the menu shows above the account bar. */
	@media (max-height: 800px) {
		.ui-sidebar { padding-block: 6px; }
		.top { margin-bottom: 2px; }
		.section + .section { margin-top: 6px; }
		.sec { height: 20px; padding-top: 3px; }
		ul { gap: 0; }
	}
	@media (max-width: 767px) { .ui-sidebar { display: none; } }
</style>
