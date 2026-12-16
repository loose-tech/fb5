<script lang="ts">
	import { auth } from '#lib/global.ts';

	const sUrl = import.meta.env.VITE_API_URL;
	let email = $state('');
	let link = $state('');
	let msg = $state('');
	let step = $state<'send' | 'sent'>('send');

	const inp =
		'w-full rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-2 text-sm text-zinc-100 placeholder-zinc-500 outline-none focus:border-zinc-500';
	const btn =
		'w-full rounded-lg bg-zinc-100 py-2 text-sm font-medium text-zinc-900 hover:bg-white';
	const ghost =
		'w-full rounded-lg border border-zinc-700 py-2 text-center text-sm text-zinc-200 hover:bg-zinc-800';

	async function send() {
		if (!email) return;
		msg = '';
		const res = await fetch(`${sUrl}/shop`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			credentials: 'include',
			body: JSON.stringify({ email })
		});
		const body = await res.json().catch(() => null);
		if (!res.ok) {
			msg = body?.error ?? `failed (${res.status})`;
			return;
		}
		msg = body?.message ?? 'sign-in link sent';
		if (body?.link) link = body.link;
		step = 'sent';
	}

	// the link itself completes login (GET /shop/confirm redirects back here)
</script>

<p class="mb-1 text-center text-lg font-semibold text-zinc-100">Email login</p>
<p class="mb-4 text-center text-[11px] text-zinc-400">
	{step === 'send' ? 'send a sign-in link to your email' : 'check your email and click the link'}
</p>
<div class="flex flex-col gap-3">
	<input bind:value={email} type="text" placeholder="email" class={inp} />
	{#if step === 'send'}
		<button type="button" class={btn} onclick={send}>send link</button>
	{:else}
		{#if link}
			<a href={link} class={ghost}>open sign-in link (dev)</a>
		{/if}
		<button
			type="button"
			onclick={() => {
				step = 'send';
				link = '';
				msg = '';
			}}
			class="text-center text-xs text-zinc-500 hover:text-zinc-300">back</button
		>
	{/if}
	{#if msg}
		<p class="text-xs text-zinc-400">{msg}</p>
	{/if}
</div>
