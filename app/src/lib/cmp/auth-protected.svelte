<script lang="ts">
	import { auth } from '#lib/global.ts';
	import type { Snippet } from 'svelte';
	import Auth from './auth.svelte';
	interface Props {
		children: Snippet;
	}
	let { children }: Props = $props();
</script>

{#if $auth}
	{@render children()}
{:else}
	<Auth />
{/if}
