<template>
  <k-divider class="mx-4" />
  <div class="d-flex align-center ga-5 w-100 px-4 py-3 action-bar-row">
    <!--
    <k-card class="checkout-total-summary pa-3" variant="outlined" rounded="lg">
      <div class="checkout-total-line">
        <span class="checkout-total-label text-medium-emphasis">Total USD</span>
        <span class="checkout-total-value">{{ totalSummary.first }}</span>
      </div>
      <div class="checkout-total-line mt-2">
        <span class="checkout-total-label text-medium-emphasis">Equivalent LBP</span>
        <span class="checkout-total-value">{{ totalSummary.second }}</span>
      </div>
    </k-card>
    -->
    <div class="d-flex flex-row ga-2 hold-void-column">
      <k-btn
        height="64"
        rounded="lg"
        variant="text"
        color="grey-darken-2"
        :disabled="!hasItems"
        @click="ask('void')"
      >
        <div class="d-flex flex-column align-center">
          <k-icon icon="mdi-close-circle-outline" size="22" class="mb-1" />
          {{ t("Cancel") }}
        </div>
      </k-btn>
      <k-btn
        height="64"
        rounded="lg"
        variant="text"
        color="grey-darken-2"
        :aria-label="t('Invoice note')"
        data-test="note-open"
        @click="$emit('note')"
      >
        <div class="d-flex flex-column align-center">
          <k-icon
            :icon="hasNote ? 'mdi-check-circle' : 'mdi-note-text-outline'"
            :color="hasNote ? 'green-darken-2' : undefined"
            size="22"
            class="mb-1"
            data-test="note-icon"
          />
          {{ t("Note") }}
        </div>
      </k-btn>
      <k-btn
        height="64"
        rounded="lg"
        variant="text"
        color="grey-darken-2"
        :disabled="!hasItems || mode === 'settlement'"
        @click="ask('hold')"
      >
        <div class="d-flex flex-column align-center">
          <k-icon icon="mdi-pause" size="22" class="mb-1" />
          {{ t("Hold") }}
        </div>
      </k-btn>
    </div>
    <!-- A raised key, like a real till's: it sinks onto its lip when pressed. -->
    <button
      type="button"
      class="checkout-button"
      :class="[`checkout-button--${mode === 'exchange' ? 'exchange' : 'sale'}`, { 'checkout-button--blocked': !canCheckout }]"
      @click="$emit('checkout')"
    >
      <span class="checkout-content">
        <k-icon :icon="mode === 'exchange' ? 'mdi-swap-horizontal' : 'mdi-cash-register'" size="26" class="checkout-icon" />
        <span class="checkout-label">{{ checkoutLabel }}</span>
      </span>
    </button>
  </div>

  <k-dialog v-model="dialog" max-width="350">
    <k-card>
      <k-card-title>{{ t("Confirm") }} {{ action === "hold" ? t("hold") : t("cancel") }}</k-card-title>
      <k-card-text>
        <template v-if="action === 'hold'"> {{ t("Save the current invoice to hold?") }} </template>
        <template v-else>
          <template v-if="mode === 'exchange'">
            {{ t("Cancel the exchange?") }}
          </template>
          <template v-else-if="mode === 'settlement'">
            {{ t("Cancel the settlement?") }}
          </template>
          <template v-else>
            {{ t("Cancel the current invoice?") }}
          </template>
        </template>
      </k-card-text>
      <k-card-actions>
        <k-spacer />
        <k-btn variant="text" @click="dialog = false">{{ t("Cancel") }}</k-btn>
        <k-btn
          color="primary"
          variant="flat"
          @click="doConfirm"
          >{{ t("Confirm") }}</k-btn
        >
      </k-card-actions>
    </k-card>
  </k-dialog>
</template>

<script setup lang="ts">
import { ref, computed } from "vue";
import { t } from "@/i18n";

const emit = defineEmits<{ hold: []; void: []; cancelMode: []; checkout: []; note: [] }>();
const props = defineProps<{
  total: number;
  totalSummary: { first: string; second: string };
  canCheckout: boolean;
  hasItems: boolean;
  mode?: "sale" | "exchange" | "settlement";
  // The sale has a note: the Note button shows it.
  hasNote?: boolean;
}>();

const mode = computed(() => props.mode ?? "sale");
// Both exchange and settlement mode lock the client. An exchange can be
// held (it comes back as the same exchange); a settlement can't. Cancel is
// available in all modes.
const checkoutLabel = computed(() =>
  mode.value === "exchange" ? t("Exchange") : mode.value === "settlement" ? t("Change Settlement") : t("Check Out"),
);

const dialog = ref(false);
const action = ref<"hold" | "void">("hold");

function ask(act: "hold" | "void") {
  action.value = act;
  dialog.value = true;
}
function doConfirm() {
  if (action.value === "hold") emit("hold");
  else if (mode.value !== "sale") emit("cancelMode");
  else emit("void");
  dialog.value = false;
}
</script>

<style scoped>
.action-bar-row {
  flex-shrink: 0;
}

/* Cancel, Note and Hold sit together on the left, close to each other. */
.hold-void-column {
  flex: 0 0 auto;
  gap: 0 !important;
}

.hold-void-column > .k-btn {
  flex: 0 0 auto;
  min-width: 0 !important;
  padding-inline: 6px !important;
  font-size: 0.8rem;
}

.checkout-total-summary {
  border-color: rgba(var(--k-theme-on-surface), 0.18);
  font-size: 1rem;
  flex: 1 1 0;
  min-width: 0;
}

.checkout-button {
  /* Sale: a green key. Exchange swaps the three colours for amber. */
  --key-top: #4caf50;
  --key-bottom: #2e7d32;
  --key-lip: #1b5e20;
  flex: 0 0 auto;
  width: 240px;
  margin-inline: auto;
  min-width: 0;
  height: 72px;
  margin-bottom: 10px;
  position: relative;
  border: 0;
  border-radius: 16px;
  color: #fff;
  cursor: pointer;
  background: linear-gradient(180deg, var(--key-top) 0%, var(--key-bottom) 100%);
  box-shadow:
    inset 0 2px 0 rgba(255, 255, 255, 0.35),
    inset 0 -3px 0 rgba(0, 0, 0, 0.18),
    0 6px 0 var(--key-lip),
    0 10px 14px rgba(0, 0, 0, 0.28);
  text-shadow: 0 -1px 0 rgba(0, 0, 0, 0.35);
  transition: transform 0.06s ease, box-shadow 0.06s ease, filter 0.15s ease;
  -webkit-tap-highlight-color: transparent;
}
/* Gloss on the top half of the key. */
.checkout-button::before {
  content: "";
  position: absolute;
  inset: 3px 6px 50% 6px;
  border-radius: 13px 13px 40% 40% / 13px 13px 12px 12px;
  background: linear-gradient(180deg, rgba(255, 255, 255, 0.28), rgba(255, 255, 255, 0));
  pointer-events: none;
}
.checkout-button:hover {
  filter: brightness(1.05);
}
.checkout-button:active {
  transform: translateY(5px);
  box-shadow:
    inset 0 2px 4px rgba(0, 0, 0, 0.25),
    0 1px 0 var(--key-lip),
    0 2px 4px rgba(0, 0, 0, 0.25);
}
.checkout-button--exchange {
  --key-top: #ffa726;
  --key-bottom: #ef6c00;
  --key-lip: #b34700;
}

.checkout-content {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0;
  font-size: 0.95rem;
  font-weight: 800;
  letter-spacing: 0.02em;
}
.checkout-icon {
  filter: drop-shadow(0 -1px 0 rgba(0, 0, 0, 0.3));
}

.checkout-total-line {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  line-height: 1.15;
}

.checkout-total-label {
  font-size: 0.85rem;
}

.checkout-total-value {
  color: rgb(var(--k-theme-on-surface));
  font-weight: 600;
  font-size: 1.05rem;
  line-height: 1.2;
}
/* Not disabled: a click while blocked tells the cashier what's missing. It
   looks like an unlit key: grey, flatter, no gloss. */
.checkout-button--blocked {
  --key-top: #bdbdbd;
  --key-bottom: #9e9e9e;
  --key-lip: #757575;
  text-shadow: none;
}
.checkout-button--blocked::before {
  opacity: 0.4;
}
</style>
