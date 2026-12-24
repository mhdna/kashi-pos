// The seasons get their own colour and icon so the cashier can tell
// them apart at a glance -- on the picker's tiles (SaleOptionPicker.vue) and on the cart
// line's chip (InvoiceItems.vue). Any other option central adds uses the
// primary look.
export function saleOptionLook(name: string): { color: string; icon: string } {
  switch (name.toLowerCase()) {
    case "summer":
      return { color: "#FF7A00", icon: "mdi-weather-sunny" };
    case "winter":
      return { color: "#1E90FF", icon: "mdi-weather-pouring" };
    case "spring":
      return { color: "#2E7D32", icon: "mdi-flower-tulip" };
    default:
      return { color: "primary", icon: "mdi-tag-outline" };
  }
}

// A choice as the backend sends it (products.go saleOptionsMap): a percent, or
// a deal's label ("$10", "B1G2").
export type SaleOption = { name: string; discount: number; discountListName?: string; dealLabel?: string };

// What the line gets as this choice, short; empty when it gets nothing. A name
// that already says it ("50% stand") still shows it: the name is typed by hand
// and this is what will be charged.
export function saleOptionGives(option: SaleOption): string {
  if (option.dealLabel) return option.dealLabel;
  return option.discount > 0 ? `-${option.discount}%` : "";
}
