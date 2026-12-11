<script lang="ts">
	import { Button, Text } from '../ui8kit/compose';
	import LucideIcon from '../ui8kit/icons/LucideIcon.svelte';
	import type { InlineButton, Message } from './lib/api';
	import { displayName, preview, time } from './lib/store.svelte';
	import MessageText from './MessageText.svelte';

	let {
		msg,
		mine,
		group,
		canDelete,
		onbutton,
		oncommand,
		onreply,
		onedit,
		ondelete
	}: {
		msg: Message;
		mine: boolean;
		group: boolean;
		canDelete: boolean;
		onbutton: (b: InlineButton) => void;
		oncommand: (c: string) => void;
		onreply: () => void;
		onedit: () => void;
		ondelete: () => void;
	} = $props();

	const service = $derived(!msg.text && (msg.group_chat_created || msg.new_chat_members || msg.left_chat_member || msg.new_chat_title));
	let pending = $state<string | null>(null);

	async function press(b: InlineButton) {
		pending = b.callback_data ?? null;
		try {
			await onbutton(b);
		} finally {
			pending = null;
		}
	}
</script>

{#if service}
	<div class="my-2 text-center"><Text tag="span" size="xs" class="rounded-full bg-muted px-3 py-1 text-muted-foreground">{preview(msg)}</Text></div>
{:else}
	<div class={['group/msg flex', mine ? 'justify-end' : 'justify-start']} id={`m${msg.message_id}`}>
		<div class="max-w-[85%] md:max-w-[70%]">
			<div class={['rounded px-3 py-2 shadow-sm', mine ? 'bg-primary text-primary-foreground' : 'bg-card text-card-foreground inset-ring inset-ring-border']}>
				{#if group && !mine && msg.from}
					<Text size="xs" weight="semibold" class="text-primary">{displayName(msg.from)}{#if msg.from.is_bot}&nbsp;🤖{/if}</Text>
				{/if}
				{#if msg.via_bot}<Text size="xs" class="opacity-70">через @{msg.via_bot.username}</Text>{/if}
				{#if msg.reply_to_message}
					<a href={`#m${msg.reply_to_message.message_id}`} class="mb-1 block border-l-2 border-current pl-2 text-xs opacity-80">
						<span class="font-semibold">{displayName(msg.reply_to_message.from)}</span>
						<span class="line-clamp-1">{preview(msg.reply_to_message)}</span>
					</a>
				{/if}
				<Text tag="div" size="sm"><MessageText text={msg.text ?? ''} entities={msg.entities} inverted={mine} {oncommand} /></Text>
				<div class="mt-1 flex items-center justify-end gap-1 text-[11px] opacity-70">
					{#if msg.edit_date}<span>изменено</span>{/if}
					<span>{time(msg.date)}</span>
				</div>
			</div>
			{#if msg.reply_markup?.inline_keyboard?.length}
				<div class="mt-1 space-y-1">
					{#each msg.reply_markup.inline_keyboard as row, r (r)}
						<div class="flex gap-1">
							{#each row as b, i (i)}
								<Button size="sm" variant="secondary" class="flex-1 truncate" disabled={pending !== null} onclick={() => press(b)}>
									{#if pending !== null && pending === b.callback_data}…{/if}{b.text}{#if b.url}&nbsp;<LucideIcon name="external-link" size={12} />{/if}
								</Button>
							{/each}
						</div>
					{/each}
				</div>
			{/if}
			<div class={['mt-0.5 flex gap-1 opacity-0 transition-opacity group-hover/msg:opacity-100 focus-within:opacity-100', mine ? 'justify-end' : 'justify-start']}>
				<Button size="sm" variant="ghost" class="h-6 px-2 text-xs" onclick={onreply}>Ответить</Button>
				{#if mine}<Button size="sm" variant="ghost" class="h-6 px-2 text-xs" onclick={onedit}>Изменить</Button>{/if}
				{#if canDelete}<Button size="sm" variant="ghost" class="h-6 px-2 text-xs text-destructive" onclick={ondelete}>Удалить</Button>{/if}
			</div>
		</div>
	</div>
{/if}
