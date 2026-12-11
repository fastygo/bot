<script lang="ts">
	import type { Entity } from './lib/api';

	// Renders text with its entities (UTF-16 offsets, as in the Bot API): commands are clickable, urls are links.
	let { text, entities = [], inverted = false, oncommand }: { text: string; entities?: Entity[]; inverted?: boolean; oncommand: (cmd: string) => void } = $props();
	const accent = $derived(inverted ? 'underline decoration-dotted underline-offset-2' : 'text-primary');

	type Part = { kind: 'text' | 'bot_command' | 'mention' | 'url'; value: string };
	const parts = $derived.by(() => {
		const units = text.split('').map((_, i) => text.charCodeAt(i)); // UTF-16 code units
		const out: Part[] = [];
		let at = 0;
		const sub = (a: number, b: number) => String.fromCharCode(...units.slice(a, b));
		for (const e of [...entities].sort((a, b) => a.offset - b.offset)) {
			if (e.offset < at || !['bot_command', 'mention', 'url'].includes(e.type)) continue;
			if (e.offset > at) out.push({ kind: 'text', value: sub(at, e.offset) });
			out.push({ kind: e.type as Part['kind'], value: sub(e.offset, e.offset + e.length) });
			at = e.offset + e.length;
		}
		if (at < units.length) out.push({ kind: 'text', value: sub(at, units.length) });
		return out;
	});
	const safe = (u: string) => (/^https?:\/\//i.test(u) ? u : 'https://' + u);
</script>

<span class="whitespace-pre-wrap break-words">{#each parts as p, i (i)}{#if p.kind === 'bot_command'}<button type="button" class={[accent, 'underline-offset-2 hover:underline']} onclick={() => oncommand(p.value)}>{p.value}</button>{:else if p.kind === 'url'}<a class={[accent, 'underline']} href={safe(p.value)} target="_blank" rel="noopener noreferrer">{p.value}</a>{:else if p.kind === 'mention'}<span class={accent}>{p.value}</span>{:else}{p.value}{/if}{/each}</span>
