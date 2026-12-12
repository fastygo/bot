<script lang="ts">
	import { Button, Card, CardContent, CardDescription, CardHeader, CardTitle, Input, Label, Stack, Text } from '../ui8kit/compose';
</script>

<main class="grid min-h-full place-items-center bg-muted p-4">
	<Card class="w-full max-w-sm">
		<CardHeader>
			<CardTitle>fastygo bot</CardTitle>
			<CardDescription>Мессенджер с ботами, как Telegram, на вашем сервере.</CardDescription>
		</CardHeader>
		<CardContent>
			<Stack gap="4">
				<form method="post" action="/auth/login">
					<Stack gap="4">
						<Stack gap="2">
							<Label for="username">Логин</Label>
							<Input class="w-full" id="username" name="username" type="text" autocomplete="username" autocapitalize="none" required />
						</Stack>
						<Stack gap="2">
							<Label for="password">Пароль</Label>
							<Input class="w-full" id="password" name="password" type="password" autocomplete="current-password" required />
						</Stack>
						<Button type="submit">Войти</Button>
					</Stack>
				</form>
				<details>
					<summary class="cursor-pointer text-sm text-muted-foreground">Войти по host-токену</summary>
					<form method="post" action="/auth/login" class="mt-3">
						<Stack gap="2">
							<Label for="token">Host-токен</Label>
							<Input class="w-full" id="token" name="token" type="password" autocomplete="off" placeholder="fbh_…" required />
							<Button type="submit" variant="outline">Войти по токену</Button>
						</Stack>
					</form>
				</details>
				<Text size="xs" class="text-muted-foreground">
					Пароль: <code>bot password set NAME</code> (stdin). Ссылка без ввода: <code>bot login-url</code>.
				</Text>
			</Stack>
		</CardContent>
	</Card>
</main>
