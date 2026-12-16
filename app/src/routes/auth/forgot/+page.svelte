<script lang="ts">
	const sUrl = import.meta.env.VITE_API_URL;
	let email = $state('');
	let pass = $state('');
	let link = $state('');
	let err = $state('');
	let info = $state('');
	let step = $state<'send' | 'sent'>('send');
	const token = typeof window !== 'undefined' ? new URLSearchParams(window.location.search).get('t') : '';

	const inp =
		'w-full rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-2 text-sm text-zinc-100 placeholder-zinc-500 outline-none focus:border-zinc-500';
	const btn =
		'w-full rounded-lg bg-zinc-100 py-2 text-sm font-medium text-zinc-900 hover:bg-white';

	async function send() {
		if (!email) return;
		err = info = '';
		const res = await fetch(`${sUrl}/forgot`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			credentials: 'include',
			body: JSON.stringify({ email })
		});
		const body = await res.json().catch(() => null);
		if (!res.ok) {
			err = body?.error ?? `failed (${res.status})`;
			return;
		}
		info = body?.message ?? 'link sent';
		if (body?.link) link = body.link;
		step = 'sent';
	}

	async function reset() {
		if (!token || !pass) return;
		err = '';
		const res = await fetch(`${sUrl}/reset`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			credentials: 'include',
			body: JSON.stringify({ token, password: pass })
		});
		const body = await res.json().catch(() => null);
		if (!res.ok) {
			err = body?.error ?? `failed (${res.status})`;
			return;
		}
		window.location.href = '/auth';
	}
</script>

<div class="flex min-h-screen w-full flex-col items-center justify-center gap-4 bg-zinc-950 p-4">
	<div class="w-full max-w-xs rounded-xl border border-zinc-700/50 bg-zinc-900 p-6 shadow-xl">
		{#if token}
			<p class="mb-4 text-center text-lg font-semibold text-zinc-100">Set new password</p>
			<div class="flex flex-col gap-3">
				<input bind:value={pass} type="password" placeholder="new password" class={inp} />
				<button class={btn} onclick={reset}>reset password</button>
				{#if err}
					<p class="text-xs text-red-400">{err}</p>
				{/if}
			</div>
		{:else}
			<p class="mb-4 text-center text-lg font-semibold text-zinc-100">Reset password</p>
			<div class="flex flex-col gap-3">
				<input bind:value={email} type="text" placeholder="email" class={inp} />
				{#if step === 'send'}
					<button class={btn} onclick={send}>send link</button>
				{:else}
					{#if link}
						<a href={link} class="rounded-lg border border-zinc-700 py-2 text-center text-sm text-zinc-200 hover:bg-zinc-800">
							open reset link (dev)
						</a>
					{/if}
				{/if}
				{#if info}
					<p class="text-xs text-zinc-400">{info}</p>
				{/if}
				{#if err}
					<p class="text-xs text-red-400">{err}</p>
				{/if}
				<a href="/auth" class="text-center text-xs text-zinc-500 hover:text-zinc-300">back to login</a>
			</div>
		{/if}
	</div>
</div>
