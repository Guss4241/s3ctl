<script setup>
import { ref, computed } from 'vue'

const props = defineProps({
  diff: { type: String, default: '' },
  collapsedDefault: { type: Boolean, default: false },
})

const collapsed = ref(props.collapsedDefault)

const lines = computed(() => {
  if (!props.diff) return []
  return props.diff.split('\n').map((l) => {
    if (l.startsWith('--- ') || l.startsWith('+++ ')) return { cls: 'meta', text: l }
    if (l.startsWith('+ ')) return { cls: 'add', text: l }
    if (l.startsWith('- ')) return { cls: 'del', text: l }
    return { cls: '', text: l }
  })
})

const stats = computed(() => {
  let a = 0, d = 0
  for (const l of lines.value) {
    if (l.cls === 'add') a++
    else if (l.cls === 'del') d++
  }
  return { a, d }
})
</script>

<template>
  <div v-if="lines.length">
    <div class="diff-header">
      <button class="linkbtn" @click="collapsed = !collapsed">
        <span>{{ collapsed ? '▸' : '▾' }}</span> diff
        <span class="add">+{{ stats.a }}</span> <span class="del">−{{ stats.d }}</span>
      </button>
    </div>
    <div class="diff" v-show="!collapsed">
      <div v-for="(l, i) in lines" :key="i" class="line" :class="l.cls">{{ l.text || ' ' }}</div>
    </div>
  </div>
  <p class="muted" v-else>Aucune différence.</p>
</template>
