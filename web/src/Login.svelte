<script lang="ts">
	import { Button, Card, CardContent, CardDescription, CardHeader, CardTitle, Input, Label, Stack, Text } from '../ui8kit/compose';
</script>

<main class="grid min-h-full place-items-center bg-muted p-4">
	<Card class="w-full max-w-sm">
		<CardHeader>
			<CardTitle>fastygo bot</CardTitle>
			<CardDescription>Мессенджер с ботами, как Telegram, на вашем компьютере.</CardDescription>
		</CardHeader>
		<CardContent>
			<form method="post" action="/auth/login">
				<Stack gap="4">
					<Stack gap="2">
						<Label for="token">Host-токен</Label>
						<Input class="w-full" id="token" name="token" type="password" autocomplete="off" placeholder="fbh_…" required />
					</Stack>
					<Button type="submit">Войти</Button>
					<Text size="xs" class="text-muted-foreground">
						Ссылка без ввода токена: <code>bot login-url</code>. Новый токен: <code>bot token new</code>.
					</Text>
				</Stack>
			</form>
		</CardContent>
	</Card>
</main>
