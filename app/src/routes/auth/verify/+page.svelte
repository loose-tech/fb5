<script lang="ts">
	import { onMount } from 'svelte';

	const sUrl = import.meta.env.VITE_API_URL;
	let me = $state<{ email?: string; vfy?: boolean } | null>(null);
	let code = $state('');
	let err = $state('');
	let info = $state('');

	const inp =
		'w-full rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-2 text-sm text-zinc-100 placeholder-zinc-500 outline-none focus:border-zinc-500';
	const btn =
		'w-full rounded-lg bg-zinc-100 py-2 text-sm font-medium text-zinc-900 hover:bg-white disabled:opacity-50';

	async function send() {
		if (!me?.email) return;
		err = info = '';
		const res = await fetch(`${sUrl}/verify/send`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			credentials: 'include',
			body: JSON.stringify({ email: me.email })
		});
		const body = await res.json().catch(() => null);
		if (!res.ok) {
			err = body?.error ?? `failed (${res.status})`;
			return;
		}
		info = body?.message ?? 'code sent';
		if (body?.code) info += ` (dev code: ${body.code})`;
	}

	async function verify() {
		if (!me?.email || !code) return;
		err = '';
		const res = await fetch(`${sUrl}/verify`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			credentials: 'include',
			body: JSON.stringify({ email: me.email, code })
		});
		const body = await res.json().catch(() => null);
		if (!res.ok) {
			err = body?.error ?? `failed (${res.status})`;
			return;
		}
		window.location.href = '/auth';
	}

	onMount(async () => {
		const res = await fetch(`${sUrl}/me`, { credentials: 'include' });
		me = res.ok ? await res.json() : null;
	});
</script>

<div class="flex min-h-screen w-full flex-col items-center justify-center gap-4 bg-zinc-950 p-4">
	<div class="w-full max-w-xs rounded-xl border border-zinc-700/50 bg-zinc-900 p-6 shadow-xl">
		<p class="mb-4 text-center text-lg font-semibold text-zinc-100">Verify email</p>
		<div class="flex flex-col gap-3">
			{#if me?.vfy}
				<p class="text-center text-xs text-green-400">already verified</p>
				<a href="/auth" class="text-center text-xs text-zinc-400 hover:text-zinc-200">back to account</a>
			{:else}
				<p class="text-center text-[11px] text-zinc-400">for {me?.email ?? 'your account'}</p>
				<button class={btn} onclick={send}>send code</button>
				<input bind:value={code} type="text" placeholder="code" class={inp} />
				<button class={btn} onclick={verify}>verify</button>
				{#if info}
					<p class="text-xs text-zinc-400">{info}</p>
				{/if}
				{#if err}
					<p class="text-xs text-red-400">{err}</p>
				{/if}
				<a href="/auth" class="text-center text-xs text-zinc-500 hover:text-zinc-300">back</a>
			{/if}
		</div>
	</div>
</div>
