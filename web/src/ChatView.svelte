<script lang="ts">
	import { tick } from 'svelte';
	import { Badge, Button, Text } from '../ui8kit/compose';
	import LucideIcon from '../ui8kit/icons/LucideIcon.svelte';
	import { api, type InlineButton, type Message } from './lib/api';
	import Avatar from './Avatar.svelte';
	import ChatInfo from './ChatInfo.svelte';
	import Composer from './Composer.svelte';
	import MessageBubble from './MessageBubble.svelte';
	import { chatTitle, type Messenger } from './lib/store.svelte';

	let { m }: { m: Messenger } = $props();
	const chat = $derived(m.chat!);
	const messages = $derived(m.messages[chat.id] ?? []);
	const admin = $derived(chat.role === 'creator' || chat.role === 'administrator');
	let replyTo = $state<Message | null>(null);
	let editing = $state<Message | null>(null);
	let draft = $state('');
	let info = $state(false);
	let scroller: HTMLDivElement | undefined = $state();

	const subtitle = $derived(
		m.typing[chat.id]
			? `${m.typing[chat.id]} печатает…`
			: chat.type === 'group'
				? `${chat.members_count} участн.`
				: chat.peer?.is_bot
					? 'бот'
					: `@${chat.peer?.username ?? ''}`
	);

	let landed = false; // scrolled to the newest message after the history loaded

	$effect(() => {
		// Open at the newest message; then follow new ones while the reader is near the bottom.
		const n = messages.length;
		const el = scroller;
		if (!el || n === 0) return;
		const near = el.scrollHeight - el.scrollTop - el.clientHeight < 200;
		tick().then(() => {
			if (!landed || near) el.scrollTop = el.scrollHeight;
			landed = true;
		});
	});

	async function onbutton(msg: Message, b: InlineButton) {
		if (b.url) {
			window.open(b.url, '_blank', 'noopener,noreferrer');
			return;
		}
		if (b.switch_inline_query_current_chat !== undefined) {
			const bot = msg.via_bot?.username ?? msg.from?.username;
			draft = `@${bot} ${b.switch_inline_query_current_chat}`;
			return;
		}
		if (b.copy_text) {
			await navigator.clipboard?.writeText(b.copy_text.text);
			m.toast('Скопировано');
			return;
		}
		if (!b.callback_data) return;
		try {
			const ans = await api.press(chat.id, msg.message_id, b.callback_data);
			if (ans.url) window.open(ans.url, '_blank', 'noopener,noreferrer');
			if (ans.text) m.toast(ans.text, !!ans.show_alert);
			else if (!ans.answered) m.toast('Бот не ответил — его сервер запущен?');
		} catch (e) {
			m.toast((e as Error).message);
		}
	}

	async function remove(msg: Message) {
		if (!confirm('Удалить сообщение?')) return;
		await api.remove(chat.id, msg.message_id).catch((e) => m.toast(e.message));
	}

	function edit(msg: Message) {
		editing = msg;
		replyTo = null;
		draft = msg.text ?? '';
	}
</script>

<section class="flex h-full flex-col">
	<header class="flex items-center gap-3 border-b border-border px-3 py-2">
		<Button size="sm" variant="ghost" layout="icon" class="md:hidden" aria-label="Назад" onclick={() => (m.current = null)}><LucideIcon name="arrow-left" /></Button>
		<Avatar name={chatTitle(chat)} bot={chat.type === 'private' && !!chat.peer?.is_bot} />
		<button type="button" class="min-w-0 flex-1 text-left" onclick={() => (info = true)}>
			<Text size="sm" weight="semibold" class="truncate">{chatTitle(chat)}</Text>
			<Text size="xs" class="truncate text-muted-foreground">{subtitle}</Text>
		</button>
		{#if chat.bots.length && chat.type === 'group'}<Badge size="sm" variant="outline">ботов: {chat.bots.length}</Badge>{/if}
		<Button size="sm" variant="ghost" layout="icon" aria-label="О чате" title="О чате" onclick={() => (info = true)}><LucideIcon name="info" /></Button>
	</header>
	<div bind:this={scroller} class="flex-1 space-y-2 overflow-y-auto bg-muted px-3 py-4">
		{#each messages as msg (msg.message_id)}
			<MessageBubble
				{msg}
				mine={msg.from?.id === m.me?.id}
				group={chat.type === 'group'}
				canDelete={msg.from?.id === m.me?.id || (chat.type === 'group' && admin) || chat.type === 'private'}
				onbutton={(b) => onbutton(msg, b)}
				oncommand={(c) => m.send(c)}
				onreply={() => ((replyTo = msg), (editing = null))}
				onedit={() => edit(msg)}
				ondelete={() => remove(msg)}
			/>
		{:else}
			<Text size="sm" class="py-10 text-center text-muted-foreground">
				{chat.peer?.is_bot ? 'Нажмите /start, чтобы начать' : 'Сообщений пока нет'}
			</Text>
			{#if chat.peer?.is_bot}
				<div class="text-center"><Button onclick={() => m.send('/start')}>/start</Button></div>
			{/if}
		{/each}
	</div>
	<Composer {m} {chat} bind:replyTo bind:editing bind:draft />
</section>

{#if info}
	<ChatInfo {m} {chat} onclose={() => (info = false)} />
{/if}
