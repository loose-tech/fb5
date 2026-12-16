<script lang="ts">
	const sUrl = import.meta.env.VITE_API_URL;
	let email = $state('');
	let pass = $state('');
	let err = $state('');
	let step = $state<'signup' | 'verify'>('signup');
	let link = $state('');

	const inp =
		'w-full rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-2 text-sm text-zinc-100 placeholder-zinc-500 outline-none focus:border-zinc-500';
	const btn =
		'w-full rounded-lg bg-zinc-100 py-2 text-sm font-medium text-zinc-900 hover:bg-white disabled:opacity-50';

	async function post(path: string, body: Record<string, string>) {
		const res = await fetch(`${sUrl}${path}`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			credentials: 'include',
			body: JSON.stringify(body)
		});
		return { ok: res.ok, status: res.status, data: await res.json().catch(() => null) };
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (!email || !pass) return;
		err = '';
		const res = await post('/signup', { email, password: pass });
		if (!res.ok) {
			err = res.data?.error ?? `failed (${res.status})`;
			return;
		}
		link = res.data?.link ?? '';
		step = 'verify';
	}
</script>

<div class="flex min-h-screen w-full flex-col items-center justify-center gap-4 bg-zinc-950 p-4">
	{#if step === 'signup'}
		<form
			class="w-full max-w-xs rounded-xl border border-zinc-700/50 bg-zinc-900 p-6 shadow-xl"
			onsubmit={submit}
		>
			<p class="mb-4 text-center text-lg font-semibold text-zinc-100">Create account</p>
			<div class="flex flex-col gap-3">
				<input bind:value={email} type="text" placeholder="email" class={inp} />
				<input bind:value={pass} type="password" placeholder="password (min 8)" class={inp} />
				{#if err}
					<p class="text-xs text-red-400">{err}</p>
				{/if}
				<button type="submit" class={btn}>Signup</button>
			</div>
			<div class="mt-4 text-center text-xs">
				<a href="/auth" class="text-zinc-400 hover:text-zinc-200">Have an account? Log in</a>
			</div>
		</form>
	{:else}
		<div class="w-full max-w-xs rounded-xl border border-zinc-700/50 bg-zinc-900 p-6 shadow-xl">
			<p class="mb-1 text-center text-lg font-semibold text-zinc-100">Verify your email</p>
			<p class="mb-4 text-center text-[11px] text-zinc-400">
				A verification link was sent to {email}.
			</p>
			<div class="flex flex-col gap-3">
				{#if link}
					<a
						href={link}
						class="rounded-lg border border-zinc-700 py-2 text-center text-sm text-zinc-200 hover:bg-zinc-800"
					>
						open verification link (dev)
					</a>
				{/if}
				<a href="/auth" class="text-center text-xs text-zinc-500 hover:text-zinc-300">skip for now</a>
			</div>
		</div>
	{/if}
</div>
