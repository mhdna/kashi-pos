<template>
  <!-- Kashi's "please pay" card (lib/paymentReminder.ts), after a checkout. -->
  <k-dialog :model-value="open" max-width="520" persistent>
    <div class="payment-reminder" data-test="payment-reminder">
      <img v-if="reminder?.logo" :src="reminder.logo" alt="" class="payment-reminder__logo" data-test="reminder-logo" />
      <div v-if="reminder?.badge" class="payment-reminder__badge" data-test="reminder-badge">
        <k-icon icon="mdi-alert-outline" size="20" />
        <span>{{ reminder.badge }}</span>
      </div>
      <div class="payment-reminder__title" data-test="reminder-title">{{ reminder?.title }}</div>
      <div v-if="subtitle" class="payment-reminder__subtitle" data-test="reminder-subtitle">{{ subtitle }}</div>
      <div class="payment-reminder__message" data-test="reminder-message">{{ reminder?.message }}</div>
      <div v-if="stopNote" class="payment-reminder__stop" data-test="reminder-stop">{{ stopNote }}</div>
      <div class="d-flex justify-end mt-6">
        <!-- A spinner while the cashier has to wait, then "Close". -->
        <k-btn
          :disabled="!closable"
          :loading="!closable"
          variant="flat"
          color="error"
          size="large"
          data-test="reminder-close"
          @click="close"
          >{{ t("Close") }}</k-btn
        >
      </div>
    </div>
  </k-dialog>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref } from "vue";
import { t } from "@/i18n";
import { canClose, reminderSubtitle, stopCountdown, type PaymentReminder } from "@/lib/paymentReminder";

const reminder = ref<PaymentReminder | null>(null);
const open = ref(false);
const remaining = ref(0);
const closable = computed(() => canClose(remaining.value));
const shownAt = ref(new Date());
// "This till stops working in 12 days, on 20/12/2026." when kashi set a date.
const stopNote = computed(() => {
  const left = stopCountdown(reminder.value?.stopDate ?? "", shownAt.value);
  if (!left) return "";
  if (left.days === 0) return t("This till stops working today.");
  if (left.days === 1) return t("This till stops working tomorrow, {date}.", { date: left.date });
  return t("This till stops working in {days} days, on {date}.", { days: left.days, date: left.date });
});
// kashi's subtitle, or "41.48$ (2 months due)" counted from its date.
const subtitle = computed(() => (reminder.value ? reminderSubtitle(reminder.value, shownAt.value) : ""));
let timer: ReturnType<typeof setInterval> | undefined;

function stop() {
  if (timer) clearInterval(timer);
  timer = undefined;
}

let resolveClosed: (() => void) | undefined;

// Shows the card and resolves once the cashier closes it; a null card
// (reminder off) resolves at once.
function show(card: PaymentReminder | null): Promise<void> {
  if (!card) return Promise.resolve();
  stop();
  resolveClosed?.();
  reminder.value = card;
  shownAt.value = new Date();
  remaining.value = card.lockSeconds;
  open.value = true;
  timer = setInterval(() => {
    remaining.value = Math.max(0, remaining.value - 1);
    if (remaining.value === 0) stop();
  }, 1000);
  return new Promise((resolve) => (resolveClosed = resolve));
}

function close() {
  if (!closable.value) return;
  open.value = false;
  resolveClosed?.();
  resolveClosed = undefined;
}

onUnmounted(stop);
defineExpose({ show, open });
</script>

<style scoped>
.payment-reminder {
  background: #fff;
  color: #111;
  border: 1px solid #d6dbe1;
  padding: 28px 32px 24px;
}
.payment-reminder__logo {
  display: block;
  max-height: 44px;
  max-width: 200px;
  margin-bottom: 20px;
}
.payment-reminder__badge {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  background: #f4bfbf;
  padding: 4px 12px;
  font-size: 1.05rem;
  letter-spacing: 0.03em;
  margin-bottom: 10px;
}
.payment-reminder__title {
  font-size: 1.5rem;
  font-weight: 700;
  line-height: 1.3;
}
.payment-reminder__subtitle {
  font-size: 1.15rem;
  margin-top: 6px;
}
.payment-reminder__stop {
  color: #c62828;
  font-size: 1.15rem;
  font-weight: 700;
  margin-top: 12px;
}
.payment-reminder__message {
  color: #c62828;
  font-size: 1.15rem;
  line-height: 1.5;
  margin-top: 8px;
}
</style>
