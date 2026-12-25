// One checkout at a time, and nothing scanned is lost while it runs.
//
// The sale is what was in the cart when Check Out was tapped. Until it is saved
// (kashi's "please pay" card, the questions before a sale and the printing all
// come in between) a second tap does nothing, and an item added meanwhile waits:
// it goes into the next sale, or back into this cart if the checkout stopped.
// Added at once it would be cleared with the paid cart and leave unpaid.
import { ref } from "vue";

export function createCartGate<T>(add: (item: T) => void) {
  const busy = ref(false);
  let waiting: T[] = [];

  function put(item: T) {
    if (busy.value) waiting.push(item);
    else add(item);
  }

  // Runs one checkout; false when one is running already.
  async function run(checkout: () => Promise<void>): Promise<boolean> {
    if (busy.value) return false;
    busy.value = true;
    try {
      await checkout();
    } finally {
      busy.value = false;
      const items = waiting;
      waiting = [];
      items.forEach(add);
    }
    return true;
  }

  return { busy, put, run };
}
