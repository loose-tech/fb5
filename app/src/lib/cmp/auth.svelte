<script lang="ts">
	import Input from '#cmp/input.svelte';
	import Button from './button.svelte';
	import { query } from '#lib/params.ts';
	import { preventDefault } from 'svelte/legacy';
	import { onMount } from 'svelte';
	import { auth } from '#lib/global.ts';

	interface Props {
		username?: string;
		password?: string;
		rpassword?: string;
		onsubmit?: (event: SubmitEvent) => void;
	}

	let {
		rpassword = $bindable(''),
		username = $bindable(''),
		password = $bindable(''),
		onsubmit
	}: Props = $props();
	const sUrl = import.meta.env.VITE_API_URL ?? 'http://localhost:9008/api';
	const mode = query('mode', 'login');
	let loading = $state(false);
	function toggle() {
		$mode = $mode === 'login' ? 'signup' : 'login';
	}

	async function authenticate() {
		const res = await fetch(`${sUrl}/auth`, {
			method: 'GET',
			headers: { 'Content-Type': 'application/json' }
		});

		if (!res.ok) {
			const body = await res.json().catch(() => null);
			const msg = body?.err ?? body?.msg ?? `${res.status} ${res.statusText}`;
			window.alert(msg);
			loading = false;
			throw new Error(msg);
		}
		$auth = true;
	}
	async function signinup() {
		// backend AuthInfo: { email, password, rpassword } — rpassword required
		// or AuthenticateH nil-derefs (*data.RPassword = "")
		const data = { email: username, password, rpassword };
		const res = await fetch(`${sUrl}/${$mode}`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify(data)
		});
		if (!res.ok) {
			const body = await res.json().catch(() => null);
			const msg = body?.err ?? body?.msg ?? `${res.status} ${res.statusText}`;
			window.alert(msg);
			loading = false;
			throw new Error(msg);
		}

		loading = false;
		return await res.json();
	}

	async function submit(e: SubmitEvent) {
		loading = true;
		e.preventDefault();
		await signinup();

		onsubmit?.(e);
	}
	onMount(authenticate);
</script>

{#if !$auth}
	<form class="overlay flex w-100 flex-col gap-2 p-5" onsubmit={submit}>
		<Input bind:value={username} id="username" label="Username" type="text" />
		<Input bind:value={password} id="password" label="Password" type="password" />
		{#if $mode === 'signup'}
			<Input bind:value={rpassword} id="rpassword" label="Repeat Password" type="password" />
		{/if}
		<Button type="submit">{loading ? 'loading...' : 'Signup'}</Button>
		<a href="./" class="text-[10px] text-blue-600/90 hover:underline">
			{$mode === 'login' ? 'dont have an account signup' : 'already had an account'}
		</a>
	</form>
{/if}
