import { describe, expect, it } from "vitest";
import { paymentMethodLabel } from "./paymentMethods";

describe("paymentMethodLabel", () => {
  it("shows Cash $$ as Cash $", () => {
    expect(paymentMethodLabel("Cash $$")).toBe("Cash $");
  });
  it("leaves other names alone", () => {
    for (const n of ["Cash LL", "Visa", "Whish", "Cash $"]) expect(paymentMethodLabel(n)).toBe(n);
  });
});
