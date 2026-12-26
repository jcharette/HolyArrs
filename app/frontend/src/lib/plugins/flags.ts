// Small hand-drawn flags for the Languages list (viewBox "0 0 30 20"). One country or region per language;
// regional languages use their region's flag. flagSvg(code) returns the inner markup of the svg.
const r = (x: number, y: number, w: number, h: number, c: string) => `<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="${c}"/>`;
const o = (x: number, y: number, rad: number, c: string) => `<circle cx="${x}" cy="${y}" r="${rad}" fill="${c}"/>`;
const p = (pts: string, c: string) => `<polygon points="${pts}" fill="${c}"/>`;
/** Equal horizontal stripes, top to bottom. */
const H = (...c: string[]) => c.map((x, i) => r(0, (20 / c.length) * i, 30, 20 / c.length + 0.01, x)).join('');
/** Equal vertical stripes, left to right. */
const V = (...c: string[]) => c.map((x, i) => r((30 / c.length) * i, 0, 30 / c.length + 0.01, 20, x)).join('');
const star = (cx: number, cy: number, s: number, c: string) =>
	p(Array.from({ length: 10 }, (_, i) => {
		const a = (Math.PI / 5) * i - Math.PI / 2, d = i % 2 ? s * 0.4 : s;
		return `${(cx + d * Math.cos(a)).toFixed(1)},${(cy + d * Math.sin(a)).toFixed(1)}`;
	}).join(' '), c);
const nordic = (bg: string, cr: string, inner?: string) =>
	r(0, 0, 30, 20, bg) + r(8, 0, 6, 20, cr) + r(0, 7, 30, 6, cr) + (inner ? r(9.5, 0, 3, 20, inner) + r(0, 8.5, 30, 3, inner) : '');
/** A disc with n pointed rays. */
const sun = (cx: number, cy: number, s: number, n: number, c: string, core = 0.62) =>
	p(Array.from({ length: n * 2 }, (_, i) => {
		const a = (Math.PI / n) * i - Math.PI / 2, d = i % 2 ? s * core : s;
		return `${(cx + d * Math.cos(a)).toFixed(1)},${(cy + d * Math.sin(a)).toFixed(1)}`;
	}).join(' '), c);
const crescent = (x: number, y: number, s: number, c: string, bg: string) => o(x, y, s, c) + o(x + s * 0.3, y, s * 0.8, bg);

const US = H(...Array.from({ length: 13 }, (_, i) => (i % 2 ? '#fff' : '#b22234'))) + r(0, 0, 12, 10.77, '#3c3b6e');
const IN = H('#f93', '#fff', '#138808') + o(15, 10, 2.4, '#008') + o(15, 10, 1.9, '#fff') + o(15, 10, 0.5, '#008');
const NO = nordic('#ba0c2f', '#fff', '#00205b');
const ID = H('#ce1126', '#fff');
const PH = H('#0038a8', '#ce1126') + p('0,0 17.3,10 0,20', '#fff') + o(5.5, 10, 2.2, '#fcd116') + star(1.8, 2.8, 1, '#fcd116') + star(1.8, 17.2, 1, '#fcd116') + star(14, 10, 1, '#fcd116');
const ZA = r(0, 0, 30, 20, '#fff') + H('#e03c31', '#001489') + p('0,0 15,10 0,20', '#fff') + p('0,0 3,0 30,7 30,13 3,20 0,20 12,10', '#fff')
	+ p('0,2 13,10 0,18', '#007749') + p('0,3.5 11,10 0,16.5', '#ffb81c') + p('0,5 9,10 0,15', '#000') + r(13, 7.5, 17, 5, '#007749');

const F: Record<string, string> = {
	en: US,
	es: H('#aa151b', '#f1bf00', '#f1bf00', '#aa151b'),
	'es-419': V('#006847', '#fff', '#ce1126') + o(15, 10, 2, '#8c5a2b'),
	'pt-br': r(0, 0, 30, 20, '#009c3b') + p('15,2 28,10 15,18 2,10', '#ffdf00') + o(15, 10, 4.2, '#002776'),
	'pt-pt': r(0, 0, 12, 20, '#006600') + r(12, 0, 18, 20, '#f00') + o(12, 10, 4, '#ff0') + o(12, 10, 2.6, '#f00') + r(10.8, 8, 2.4, 3.6, '#fff'),
	fr: V('#002395', '#fff', '#ed2939'),
	'fr-ca': V('#d52b1e', '#fff', '#fff', '#d52b1e') + p('15,3 16.5,6 18.5,5.5 17.5,9.5 20,8 19.5,10.5 16,12.5 15.4,16 14.6,16 14,12.5 10.5,10.5 10,8 12.5,9.5 11.5,5.5 13.5,6', '#d52b1e'),
	de: H('#000', '#d00', '#ffce00'),
	it: V('#009246', '#fff', '#ce2b37'),
	nl: H('#ae1c28', '#fff', '#21468b'),
	sv: nordic('#006aa7', '#fecc00'),
	nb: NO, nn: NO,
	da: nordic('#c8102e', '#fff'),
	fi: nordic('#fff', '#002f6c'),
	is: nordic('#02529c', '#fff', '#dc1e35'),
	ru: H('#fff', '#0039a6', '#d52b1e'),
	uk: H('#0057b7', '#ffd700'),
	pl: H('#fff', '#dc143c'),
	cs: H('#fff', '#d7141a') + p('0,0 15,10 0,20', '#11457e'),
	hu: H('#ce2939', '#fff', '#477050'),
	ro: V('#002b7f', '#fcd116', '#ce1126'),
	el: H(...Array.from({ length: 9 }, (_, i) => (i % 2 ? '#fff' : '#0d5eaf'))) + r(0, 0, 11.1, 11.1, '#0d5eaf') + r(4.44, 0, 2.22, 11.1, '#fff') + r(0, 4.44, 11.1, 2.22, '#fff'),
	sk: H('#fff', '#0b4ea2', '#ee1c25') + p('7,4 14,4 14,11 10.5,15 7,11', '#ee1c25') + r(10, 5.5, 1, 6, '#fff') + r(8.5, 7, 4, 1, '#fff'),
	bg: H('#fff', '#00966e', '#d62612'),
	sr: H('#c6363c', '#0c4076', '#fff') + p('7,4 12,4 12,11 9.5,13.5 7,11', '#c6363c') + r(9, 5, 1, 7, '#fff'),
	hr: H('#f00', '#fff', '#171796') + r(12.5, 5, 5, 6.5, '#fff') + r(12.5, 5, 1.67, 1.63, '#f00') + r(15.8, 5, 1.67, 1.63, '#f00') + r(14.17, 6.63, 1.67, 1.63, '#f00') + r(12.5, 8.26, 1.67, 1.63, '#f00') + r(15.8, 8.26, 1.67, 1.63, '#f00') + r(14.17, 9.89, 1.63, 1.61, '#f00'),
	bs: r(0, 0, 30, 20, '#002395') + p('9,0 22,0 22,20', '#fecb00') + [2, 5, 8, 11, 14, 17].map((y) => star(5.5 + y * 0.7, y + 0.5, 1, '#fff')).join(''),
	sl: H('#fff', '#005da4', '#ed1c24') + p('6,4 11,4 11,9 8.5,11 6,9', '#005da4') + p('6.5,8 8.5,5.5 10.5,8', '#fff'),
	ca: H(...Array.from({ length: 9 }, (_, i) => (i % 2 ? '#da121a' : '#fcdd09'))),
	eu: r(0, 0, 30, 20, '#d52b1e') + '<path d="M0 0L30 20M30 0L0 20" stroke="#009b48" stroke-width="3"/>' + r(13.5, 0, 3, 20, '#fff') + r(0, 8.5, 30, 3, '#fff'),
	gl: r(0, 0, 30, 20, '#fff') + p('0,0 4,0 30,17 30,20 26,20 0,3', '#0099cc'),
	cy: H('#fff', '#00b140') + p('7,13 10,7 15,6 19,8 23,5 22,9 19,11 21,14 17,13 13,15 10,13', '#d30731'),
	lt: H('#fdb913', '#006a44', '#c1272d'),
	lv: H('#9e3039', '#9e3039', '#fff', '#9e3039', '#9e3039'),
	et: H('#0072ce', '#000', '#fff'),
	be: r(0, 0, 30, 20, '#ce1720') + r(0, 13.33, 30, 6.67, '#007c30') + r(0, 0, 3.6, 20, '#fff') + [0, 5, 10, 15].map((y) => p(`1.8,${y + 0.3} 3.2,${y + 2.5} 1.8,${y + 4.7} 0.4,${y + 2.5}`, '#ce1720') + r(1.4, y + 2.1, 0.8, 0.8, '#fff')).join(''),
	ga: V('#169b62', '#fff', '#ff883e'),
	lb: H('#ed2939', '#fff', '#00a1de'),
	mt: V('#fff', '#cf142b') + r(4.1, 2, 1.8, 6, '#96918f') + r(2, 4.1, 6, 1.8, '#96918f') + o(5, 5, 0.9, '#cf142b'),
	// The green star of the Esperanto movement, and the Kurdish flag: neither stands for a state.
	eo: r(0, 0, 30, 20, '#090') + r(0, 0, 10, 10, '#fff') + star(5, 5.3, 4.2, '#090'),
	ku: H('#ed2024', '#fff', '#278e43') + sun(15, 10, 5, 21, '#febd11'),
	ky: r(0, 0, 30, 20, '#e8112d') + sun(15, 10, 6.4, 40, '#ffef00', 0.8) + o(15, 10, 4, '#e8112d') + o(15, 10, 3.4, '#ffef00')
		+ '<path d="M12 8.6q3.6 1 5.2 4.2M12.9 7.4q3.4 1.2 5 4.4M18 8.6q-3.6 1-5.2 4.2M17.1 7.4q-3.4 1.2-5 4.4" stroke="#e8112d" stroke-width="0.5" fill="none"/>',
	lo: r(0, 0, 30, 20, '#ce1126') + r(0, 5, 30, 10, '#002868') + o(15, 10, 4, '#fff'),
	tg: r(0, 0, 30, 20, '#fff') + r(0, 0, 30, 5.71, '#c00') + r(0, 14.29, 30, 5.71, '#060') + p('13.1,12.6 12.6,10.2 13.9,11 15,9.6 16.1,11 17.4,10.2 16.9,12.6', '#f8c300')
		+ [[11.4, 11], [11.9, 9.3], [13.2, 8], [15, 7.5], [16.8, 8], [18.1, 9.3], [18.6, 11]].map(([x, y]) => star(x, y, 0.8, '#f8c300')).join(''),
	'zh-cn': r(0, 0, 30, 20, '#de2910') + star(5, 5, 3, '#ffde00') + star(10, 2, 1, '#ffde00') + star(12, 4, 1, '#ffde00') + star(12, 7, 1, '#ffde00') + star(10, 9, 1, '#ffde00'),
	'zh-tw': r(0, 0, 30, 20, '#fe0000') + r(0, 0, 15, 10, '#000095') + o(7.5, 5, 3.2, '#fff') + o(7.5, 5, 2.2, '#000095') + o(7.5, 5, 1.8, '#fff'),
	ja: r(0, 0, 30, 20, '#fff') + o(15, 10, 6, '#bc002d'),
	ko: r(0, 0, 30, 20, '#fff') + '<path d="M10 10a5 5 0 0 1 10 0z" fill="#cd2e3a"/><path d="M10 10a5 5 0 0 0 10 0z" fill="#0047a0"/>'
		+ r(3, 3, 4, 1, '#000') + r(23, 3, 4, 1, '#000') + r(3, 16, 4, 1, '#000') + r(23, 16, 4, 1, '#000') + r(3, 4.6, 4, 1, '#000') + r(23, 14.4, 4, 1, '#000'),
	hi: IN, bn: H('#006a4e') + o(13.5, 10, 6, '#f42a41'), ta: IN, te: IN, ml: IN, mr: IN, gu: IN, kn: IN, pa: IN, as: IN, or: IN,
	id: ID, jv: ID, su: ID,
	ms: H(...Array.from({ length: 14 }, (_, i) => (i % 2 ? '#fff' : '#cc0001'))) + r(0, 0, 15, 11.4, '#010066') + crescent(5.5, 5.7, 4, '#fc0', '#010066') + star(10.5, 5.7, 2.6, '#fc0'),
	fil: PH, ceb: PH,
	vi: r(0, 0, 30, 20, '#da251d') + star(15, 10.5, 6, '#ff0'),
	th: H('#a51931', '#f4f5f8', '#2d2a4a', '#2d2a4a', '#f4f5f8', '#a51931'),
	tr: r(0, 0, 30, 20, '#e30a17') + crescent(11, 10, 5, '#fff', '#e30a17') + star(17.5, 10, 2.5, '#fff'),
	he: r(0, 0, 30, 20, '#fff') + r(0, 2, 30, 3, '#0038b8') + r(0, 15, 30, 3, '#0038b8')
		+ '<path d="M15 6.5l3.5 6h-7zM15 13.5l3.5-6h-7z" fill="none" stroke="#0038b8" stroke-width="0.8"/>',
	fa: H('#239f40', '#fff', '#da0000') + o(15, 10, 2, '#da0000') + o(15, 10, 1.3, '#fff'),
	ar: r(0, 0, 30, 20, '#006c35') + r(7, 6, 16, 2, '#fff') + r(8, 12, 14, 1.2, '#fff'),
	ur: r(0, 0, 30, 20, '#01411c') + r(0, 0, 7.5, 20, '#fff') + crescent(18.5, 10, 5.5, '#fff', '#01411c') + star(21.5, 7, 1.8, '#fff'),
	ps: V('#000', '#d32011', '#007a36'),
	ne: r(0, 0, 30, 20, '#fff') + p('9,0.5 21,9.5 12,9.5 21,19.5 9,19.5', '#003893') + p('10,2.5 18,8.5 10,8.5 10,10.5 18,18.5 10,18.5', '#dc143c') + o(12.5, 7, 1.2, '#fff') + o(12.5, 15, 1.4, '#fff'),
	si: r(0, 0, 30, 20, '#ffbe29') + r(1, 1, 3.5, 18, '#00534e') + r(4.5, 1, 3.5, 18, '#eb7400') + r(9, 1, 20, 18, '#8d153a') + o(19, 10, 3.5, '#ffbe29'),
	my: H('#fecb00', '#34b233', '#ea2839') + star(15, 10.8, 7, '#fff'),
	km: H('#032ea1', '#e00025', '#e00025', '#032ea1') + p('10,14 12,8 13.5,9 15,5 16.5,9 18,8 20,14', '#fff'),
	am: H('#078930', '#fcdd09', '#da121a') + o(15, 10, 4.5, '#0f47af') + star(15, 10.3, 3.2, '#fcdd09'),
	sw: p('0,0 30,0 0,20', '#1eb53a') + p('30,0 30,20 0,20', '#00a3dd') + '<path d="M0 20L30 0" stroke="#fcd116" stroke-width="7"/><path d="M0 20L30 0" stroke="#000" stroke-width="4.5"/>',
	zu: ZA, af: ZA,
	uz: H('#0099b5', '#fff', '#1eb53a') + r(0, 6.4, 30, 0.6, '#ce1126') + r(0, 13, 30, 0.6, '#ce1126') + crescent(4.5, 3.3, 2.3, '#fff', '#0099b5'),
	kk: r(0, 0, 30, 20, '#00afca') + o(15, 9, 3.6, '#fec50c') + r(2, 2, 1.2, 16, '#fec50c') + '<path d="M11 15.5q4 2 8 0" stroke="#fec50c" fill="none" stroke-width="1"/>',
	az: H('#00b5e2', '#ef3340', '#509e2f') + crescent(14, 10, 3, '#fff', '#ef3340') + star(17.5, 10, 1.3, '#fff'),
	ka: r(0, 0, 30, 20, '#fff') + r(13, 0, 4, 20, '#f00') + r(0, 8, 30, 4, '#f00')
		+ [[6.5, 4], [23.5, 4], [6.5, 16], [23.5, 16]].map(([x, y]) => r(x - 1.8, y - 0.5, 3.6, 1, '#f00') + r(x - 0.5, y - 1.8, 1, 3.6, '#f00')).join(''),
	hy: H('#d90012', '#0033a0', '#f2a800'),
	mn: V('#da2032', '#015197', '#da2032') + o(5, 6, 1.3, '#ffd900') + r(3.8, 8, 2.4, 7, '#ffd900'),
	sq: r(0, 0, 30, 20, '#e41e20') + p('15,4 19,6 23,4 21,9 18,10 17,14 15,16 13,14 12,10 9,9 7,4 11,6', '#000'),
	mk: r(0, 0, 30, 20, '#d20000') + p('0,0 4,0 15,10 0,3', '#ffe600') + p('30,0 26,0 15,10 30,3', '#ffe600') + p('0,20 4,20 15,10 0,17', '#ffe600') + p('30,20 26,20 15,10 30,17', '#ffe600')
		+ p('13.5,0 16.5,0 15,10', '#ffe600') + p('13.5,20 16.5,20 15,10', '#ffe600') + p('0,8.5 0,11.5 15,10', '#ffe600') + p('30,8.5 30,11.5 15,10', '#ffe600') + o(15, 10, 3.2, '#d20000') + o(15, 10, 2.6, '#ffe600'),
};

/** Inner svg markup for viewBox "0 0 30 20", or '' when the language has no flag. */
export function flagSvg(code: string): string {
	return F[code.toLowerCase()] ?? '';
}
