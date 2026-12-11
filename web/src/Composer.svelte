<script lang="ts">
	import { Button, Text, Textarea } from '../ui8kit/compose';
	import LucideIcon from '../ui8kit/icons/LucideIcon.svelte';
	import { api, type BotCommand, type Chat, type InlineResults, type Message } from './lib/api';
	import { displayName, preview, type Messenger } from './lib/store.svelte';

	let {
		m,
		chat,
		replyTo = $bindable(null),
		editing = $bindable(null),
		draft = $bindable('')
	}: { m: Messenger; chat: Chat; replyTo?: Message | null; editing?: Message | null; draft?: string } = $props();

	let menu = $state(false);
	let keyboardHidden = $state(false);
	let inline = $state.raw<InlineResults | null>(null);
	let inlineLoading = $state(false);
	let inlineSeq = 0;
	let inlineTimer: ReturnType<typeof setTimeout> | undefined;
	let busy = $state(false);
	const box = { focus: () => document.getElementById('composer')?.focus() };

	type Cmd = BotCommand & { bot: string };
	const commands = $derived<Cmd[]>(chat.bots.flatMap((b) => b.commands.map((c) => ({ ...c, bot: b.username }))));
	const typedCommand = $derived(/^\/\w*$/.test(draft) ? draft.slice(1).toLowerCase() : null);
	const suggestions = $derived(menu ? commands : typedCommand !== null ? commands.filter((c) => c.command.startsWith(typedCommand)) : []);
	const inlineMatch = $derived(/^@([A-Za-z][A-Za-z0-9_]{1,30}[Bb][Oo][Tt]) ([\s\S]*)$/.exec(draft));
	const keyboard = $derived(chat.reply_keyboard && !keyboardHidden ? chat.reply_keyboard : null);

	$effect(() => {
		// The inline query follows what is typed after "@bot " (debounced; a newer query wins).
		const match = inlineMatch;
		clearTimeout(inlineTimer);
		if (!match) {
			inline = null;
			inlineLoading = false;
			return;
		}
		const seq = ++inlineSeq;
		inlineTimer = setTimeout(async () => {
			inlineLoading = true;
			try {
				const r = await api.inline(chat.id, match[1], match[2]);
				if (seq === inlineSeq) inline = r;
			} catch (e) {
				if (seq === inlineSeq) m.toast((e as Error).message);
			} finally {
				if (seq === inlineSeq) inlineLoading = false;
			}
		}, 600);
	});

	function commandText(c: Cmd) {
		return '/' + c.command + (chat.type === 'group' && chat.bots.length > 1 ? '@' + c.bot : '');
	}

	async function submit(text = draft) {
		text = text.trim();
		if (!text || busy) return;
		busy = true;
		try {
			if (editing) {
				await api.edit(chat.id, editing.message_id, text);
				editing = null;
			} else {
				await m.send(text, replyTo?.message_id ?? 0);
				replyTo = null;
			}
			if (text === draft.trim()) draft = '';
			menu = false;
		} catch (e) {
			m.toast((e as Error).message);
		} finally {
			busy = false;
			box.focus();
		}
	}

	async function choose(id: string) {
		if (!inline) return;
		try {
			await api.choose(chat.id, inline.query_id, id);
			draft = '';
			inline = null;
		} catch (e) {
			m.toast((e as Error).message);
		}
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
			e.preventDefault();
			if (suggestions.length && typedCommand !== null) void submit(commandText(suggestions[0]));
			else void submit();
		} else if (e.key === 'Escape') {
			menu = false;
			replyTo = null;
			if (editing) {
				editing = null;
				draft = '';
			}
		}
	}

	function pressKey(text: string) {
		void submit(text);
		if (chat.reply_keyboard?.one_time_keyboard) keyboardHidden = true;
	}
</script>

<div class="relative border-t border-border bg-background">
	{#if suggestions.length}
		<ul class="absolute inset-x-2 bottom-full mb-2 max-h-64 overflow-y-auto rounded bg-popover text-popover-foreground shadow-lg inset-ring inset-ring-border" role="listbox" aria-label="Команды">
			{#each suggestions as c (c.bot + c.command)}
				<li>
					<button type="button" class="flex w-full items-baseline gap-3 px-3 py-2 text-left hover:bg-accent" onclick={() => submit(commandText(c))}>
						<Text tag="span" size="sm" weight="semibold">/{c.command}</Text>
						<Text tag="span" size="xs" class="flex-1 truncate text-muted-foreground">{c.description}</Text>
						{#if chat.bots.length > 1}<Text tag="span" size="xs" class="text-muted-foreground">@{c.bot}</Text>{/if}
					</button>
				</li>
			{/each}
		</ul>
	{/if}
	{#if inlineMatch}
		<div class="absolute inset-x-2 bottom-full mb-2 max-h-72 overflow-y-auto rounded bg-popover text-popover-foreground shadow-lg inset-ring inset-ring-border" aria-label="Инлайн-результаты">
			{#if inlineLoading && !inline}
				<Text size="sm" class="p-3 text-muted-foreground">@{inlineMatch[1]} думает…</Text>
			{:else if inline && inline.results.length}
				{#each inline.results as r (r.id)}
					<button type="button" class="block w-full px-3 py-2 text-left hover:bg-accent" onclick={() => choose(r.id)}>
						<Text size="sm" weight="semibold">{r.title ?? r.id}</Text>
						{#if r.description}<Text size="xs" class="line-clamp-2 text-muted-foreground">{r.description}</Text>{/if}
					</button>
				{/each}
			{:else if inline}
				<Text size="sm" class="p-3 text-muted-foreground">{inline.answered ? 'Нет результатов' : `@${inline.bot.username} не ответил — его сервер запущен?`}</Text>
			{/if}
		</div>
	{/if}
	{#if replyTo || editing}
		<div class="flex items-center gap-2 border-b border-border px-3 py-2">
			<LucideIcon name={editing ? 'pencil' : 'reply'} class="text-primary" />
			<div class="min-w-0 flex-1">
				<Text size="xs" weight="semibold" class="text-primary">{editing ? 'Редактирование' : `Ответ ${displayName(replyTo?.from)}`}</Text>
				<Text size="xs" class="truncate text-muted-foreground">{preview(editing ?? replyTo ?? undefined)}</Text>
			</div>
			<Button size="sm" variant="ghost" layout="icon" aria-label="Отменить" onclick={() => ((replyTo = null), editing && ((editing = null), (draft = '')))}><LucideIcon name="x" /></Button>
		</div>
	{/if}
	<div class="flex items-end gap-2 p-2">
		{#if commands.length}
			<Button size="sm" variant={menu ? 'secondary' : 'ghost'} class="h-10" aria-label="Меню команд" title="Меню команд" onclick={() => (menu = !menu)}>
				<LucideIcon name="menu" /> <span class="hidden sm:inline">Меню</span>
			</Button>
		{/if}
		<Textarea
			id="composer"
			rows={1}
			class="max-h-40 min-h-10 flex-1 resize-none"
			placeholder={chat.reply_keyboard?.input_field_placeholder || 'Сообщение'}
			value={draft}
			oninput={(e: Event) => (draft = (e.currentTarget as HTMLTextAreaElement).value)}
			onkeydown={keydown}
			aria-label="Сообщение"
		/>
		{#if chat.reply_keyboard}
			<Button size="sm" variant="ghost" layout="icon" class="h-10" aria-label="Клавиатура бота" title="Клавиатура бота" onclick={() => (keyboardHidden = !keyboardHidden)}>
				<LucideIcon name={keyboardHidden ? 'keyboard' : 'keyboard-off'} />
			</Button>
		{/if}
		<Button class="h-10" disabled={!draft.trim() || busy} onclick={() => submit()} aria-label="Отправить">
			<LucideIcon name={editing ? 'check' : 'send'} />
		</Button>
	</div>
	{#if keyboard}
		<div class="space-y-1 border-t border-border bg-muted p-2" aria-label="Клавиатура бота">
			{#each keyboard.keyboard as row, r (r)}
				<div class="flex gap-1">
					{#each row as k, i (i)}
						<Button variant="outline" size={keyboard.resize_keyboard ? 'sm' : 'default'} class="flex-1 bg-background" onclick={() => pressKey(k.text)}>{k.text}</Button>
					{/each}
				</div>
			{/each}
		</div>
	{/if}
</div>
