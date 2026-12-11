<script lang="ts">
	import { onDestroy } from 'svelte';
	import { Button, Input, Text } from '../ui8kit/compose';
	import LucideIcon from '../ui8kit/icons/LucideIcon.svelte';
	import { api } from './lib/api';
	import { Messenger } from './lib/store.svelte';
	import ChatList from './ChatList.svelte';
	import ChatView from './ChatView.svelte';
	import NewChat from './NewChat.svelte';
	import Toasts from './Toasts.svelte';

	const m = new Messenger();
	let filter = $state('');
	let creating = $state<null | 'private' | 'group'>(null);
	let error = $state('');

	m.start().catch((e) => (error = e.message));
	onDestroy(() => m.stop());

	function toggleTheme() {
		const dark = document.documentElement.classList.toggle('dark');
		localStorage.setItem('theme', dark ? 'dark' : 'light');
	}

	async function logout() {
		await api.logout().catch(() => {});
		location.reload();
	}
</script>

<div class="flex h-full bg-background text-foreground">
	<aside class={['flex w-full flex-col border-r border-border md:w-80', m.current !== null && 'hidden md:flex']}>
		<header class="flex items-center gap-2 border-b border-border p-3">
			<Input size="sm" placeholder="Поиск" value={filter} oninput={(e: Event) => (filter = (e.currentTarget as HTMLInputElement).value)} aria-label="Поиск чатов" />
			<Button size="sm" variant="ghost" layout="icon" title="Новый чат" aria-label="Новый чат" onclick={() => (creating = 'private')}>
				<LucideIcon name="square-pen" />
			</Button>
			<Button size="sm" variant="ghost" layout="icon" title="Новая группа" aria-label="Новая группа" onclick={() => (creating = 'group')}>
				<LucideIcon name="users" />
			</Button>
		</header>
		{#if error}<Text size="sm" class="p-3 text-destructive">{error}</Text>{/if}
		<ChatList {m} {filter} />
		<footer class="flex items-center gap-2 border-t border-border p-3">
			<span class={['size-2 rounded-full', m.online ? 'bg-primary' : 'bg-destructive']} title={m.online ? 'онлайн' : 'нет связи'}></span>
			<Text tag="span" size="xs" class="flex-1 truncate text-muted-foreground">@{m.me?.username ?? '…'}</Text>
			<Button size="sm" variant="ghost" layout="icon" title="Тема" aria-label="Сменить тему" onclick={toggleTheme}><LucideIcon name="sun-moon" /></Button>
			<Button size="sm" variant="ghost" layout="icon" title="Выйти" aria-label="Выйти" onclick={logout}><LucideIcon name="log-out" /></Button>
		</footer>
	</aside>
	<main class={['min-w-0 flex-1', m.current === null && 'hidden md:block']}>
		{#if m.chat}
			{#key m.chat.id}
				<ChatView {m} />
			{/key}
		{:else}
			<div class="grid h-full place-items-center p-6 text-center">
				<div class="space-y-3">
					<Text size="lg" weight="semibold">Выберите чат</Text>
					<Text size="sm" class="text-muted-foreground">Создайте бота в BotFather: /newbot</Text>
					<Button variant="outline" onclick={() => m.openPrivate('BotFather')}>Открыть BotFather</Button>
				</div>
			</div>
		{/if}
	</main>
</div>

{#if creating}
	<NewChat {m} mode={creating} onclose={() => (creating = null)} />
{/if}
<Toasts {m} />
