<script lang="ts">
	import { Badge, Text } from '../ui8kit/compose';
	import Avatar from './Avatar.svelte';
	import { chatTitle, preview, time, type Messenger } from './lib/store.svelte';

	let { m, filter = '' }: { m: Messenger; filter?: string } = $props();
	const shown = $derived(m.chats.filter((c) => chatTitle(c).toLowerCase().includes(filter.toLowerCase())));
</script>

<nav aria-label="Чаты" class="flex-1 overflow-y-auto">
	{#each shown as c (c.id)}
		<button
			type="button"
			class={['flex w-full items-center gap-3 px-3 py-2 text-left transition-colors hover:bg-accent', m.current === c.id && 'bg-accent']}
			aria-current={m.current === c.id ? 'true' : undefined}
			onclick={() => m.open(c.id)}
		>
			<Avatar name={chatTitle(c)} bot={c.type === 'private' && !!c.peer?.is_bot} />
			<span class="min-w-0 flex-1">
				<span class="flex items-center gap-2">
					<Text tag="span" size="sm" weight="semibold" class="truncate">{chatTitle(c)}</Text>
					{#if c.type === 'group'}<Badge size="sm" variant="secondary">группа</Badge>{/if}
					{#if c.type === 'private' && c.peer?.is_bot}<Badge size="sm" variant="outline">бот</Badge>{/if}
					<span class="flex-1"></span>
					{#if c.last_message}<Text tag="span" size="xs" class="text-muted-foreground">{time(c.last_message.date)}</Text>{/if}
				</span>
				<Text tag="span" size="xs" class="block truncate text-muted-foreground">
					{#if m.typing[c.id]}<em>{m.typing[c.id]} печатает…</em>{:else}{preview(c.last_message)}{/if}
				</Text>
			</span>
		</button>
	{:else}
		<Text size="sm" class="p-4 text-muted-foreground">Чатов пока нет. Начните с BotFather — он выдаст токен для вашего бота.</Text>
	{/each}
</nav>
