<template>
  <!-- mousedown.prevent keeps the phone field focused (and its caret where
       it was) while a key is tapped. -->
  <div class="phone-pad">
    <k-btn
      v-for="key in visibleKeys"
      :key="key.value"
      class="phone-pad-key"
      :class="{
        'phone-pad-key--clear': key.value === 'clear',
        'phone-pad-key--arrow': !!key.arrow,
      }"
      size="small"
      variant="tonal"
      :aria-label="key.label"
      @mousedown.prevent
      @click="press(key.value)"
    >
      <k-icon v-if="key.icon" :icon="key.icon" :size="key.arrow ? undefined : 20" />
      <template v-else>{{ key.text }}</template>
    </k-btn>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { t } from "@/i18n";
import { playClickSound, playDtmfSound } from "@/lib/sound";

const props = withDefaults(defineProps<{ showArrows?: boolean }>(), { showArrows: true });
const emit = defineEmits<{ press: [key: string] }>();

type Key = { value: string; label: string; text?: string; icon?: string; arrow?: boolean };
const digit = (d: string): Key => ({ value: d, label: d, text: d });
// A computed so the labels follow the till language when it is toggled.
const keys = computed<Key[]>(() => [
  ...["1", "2", "3", "4", "5", "6", "7", "8", "9"].map(digit),
  { value: "clear", label: t("Clear phone number"), text: "C" },
  digit("0"),
  { value: "back", label: t("Delete digit"), icon: "mdi-backspace-outline" },
  { value: "left", label: t("Move cursor left"), icon: "mdi-chevron-left", arrow: true },
  { value: "right", label: t("Move cursor right"), icon: "mdi-chevron-right", arrow: true },
]);

const visibleKeys = computed(() => (props.showArrows ? keys.value : keys.value.filter((key) => !key.arrow)));

function press(key: string) {
  if (/^\d$/.test(key)) playDtmfSound(key);
  else playClickSound();
  emit("press", key);
}
</script>

<style scoped>
.phone-pad {
  display: grid;
  grid-template-columns: repeat(6, 1fr);
  gap: 6px;
  max-width: 360px;
  margin-inline: auto;
}

/* Six columns: three keys a row, and the two arrows half each at the foot. */
.phone-pad-key {
  grid-column: span 2;
  height: 52px !important;
  min-width: 0;
  padding: 0;
  border: 1px solid rgba(var(--k-border-color), 0.18);
  border-radius: var(--kashi-key-radius);
  font-size: 2rem !important;
  transition:
    border-color 120ms ease,
    background-color 120ms ease;
}

.phone-pad-key:hover {
  border-color: currentColor;
}

.phone-pad-key--arrow {
  grid-column: span 3;
}

</style>
