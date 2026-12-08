import { ref } from "vue";
import { GetAppSettings } from "../../wailsjs/go/main/App";
import { EventsOn } from "../../wailsjs/runtime/runtime";
import { reminderFromSettings, type PaymentReminder } from "@/lib/paymentReminder";

// Kashi's "please pay" card for this branch, shared and kept current: null
// while it is off. Read again whenever the till's settings change.
const reminder = ref<PaymentReminder | null>(null);
let loaded = false;

async function refresh() {
  try {
    reminder.value = reminderFromSettings((await GetAppSettings())?.paymentReminder);
  } catch {}
}

export function usePaymentReminder() {
  if (!loaded) {
    loaded = true;
    EventsOn("settings_changed", () => void refresh());
    void refresh();
  }
  return { reminder, refresh };
}
