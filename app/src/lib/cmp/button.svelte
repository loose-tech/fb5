<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLButtonAttributes, HTMLInputTypeAttribute } from 'svelte/elements';

	type Props = HTMLButtonAttributes & { children: Snippet; type?: HTMLInputTypeAttribute };
	var { children, type = 'button', ...rest }: Props = $props();
</script>

<button {type} {...rest} class="bg-green-400/80 p-0.5 px-2 {rest.class}">
	{@render children()}
</button>
