<template>
  <div
    ref="invoiceScroll"
    class="invoice-items mt-2 mb-2 me-0"
    :class="{
      'invoice-items--discount-chips': showDiscountChips,
    }"
  >
    <!-- Column titles, so the lines themselves carry just the numbers. The
         columns are the same widths as the lines' controls. -->
    <!-- The column header is switched off for now; each line says "Qty" again.
    <div v-if="displayItems.length" class="invoice-items-header" data-test="invoice-items-header" aria-hidden="true">
      <span class="invoice-items-header__item">{{ t("Item") }}</span>
      <span class="invoice-items-header__col invoice-header-qty">{{ t("Qty") }}</span>
      <span v-if="anyDiscountEditable" class="invoice-items-header__col invoice-header-discount">{{ t("Disc.") }}</span>
      <span class="invoice-items-header__col invoice-header-price">{{ t("Price") }}</span>
      <span class="invoice-header-delete" />
    </div>
    -->
    <div
      v-for="(item, index) in displayItems"
      :key="`${items.length - 1 - index}-${item.barcode || item.code}`"
    >
      <k-list-item :class="{ 'invoice-item-unknown': isUnknownItem(item) }">
        <template #title>
          <div class="invoice-item-title-row">
          <button
            class="invoice-item-details-trigger"
            type="button"
            :aria-label="t('Open details for {name}', { name: item.name })"
            @click.stop="openDetails(item)"
          >
            <span class="invoice-item-title-text">
              <!-- A line set to its own salesperson (not the invoice's) shows who,
                   as their avatar before the name. -->
              <span class="invoice-item-name-row">
                <InitialsAvatar
                  v-if="lineSalesperson(item)"
                  class="invoice-item-seller"
                  data-test="line-seller"
                  :name="lineSalesperson(item)!.fullName"
                  :color="salespersonColor(lineSalesperson(item)!)"
                  :size="22"
                  :title="t('Sold by {name}', { name: lineSalesperson(item)!.fullName })"
                />
                <span class="invoice-item-name text-caption font-weight-medium">{{ item.name }}</span>
              </span>
              <span class="invoice-item-code text-overline text-medium-emphasis">
                {{ item.code }}
                <!-- The colour as a dot of that colour beside its name, the size as
                     a small round pill. -->
                <span v-if="item.color || item.size" class="invoice-item-variant text-caption text-medium-emphasis ms-2">
                  <span v-if="item.color" class="invoice-item-color" data-test="line-color">
                    <ColorSwatch :name="item.color" :size="12" />{{ item.color }}
                  </span>
                  <span v-if="item.size" class="invoice-item-size" data-test="line-size">{{ item.size }}</span>
                </span>
              </span>
              <!-- The pieces of one line discounted differently: each one's,
                   as the discount field can only show one. -->
              <span
                v-if="mixedDiscounts(item)"
                class="invoice-item-exchange-note text-caption text-medium-emphasis"
                data-test="mixed-discounts"
              >
                {{ t("Discounts: {list}", { list: mixedDiscounts(item) }) }}
              </span>
              <!-- A returned line in an exchange: how its credit came about
                   when it isn't its shelf price (lib/exchangeQuote.ts). -->
              <span
                v-for="note in exchangeNotesFor(item)"
                :key="note"
                class="invoice-item-exchange-note text-caption"
                :class="exchangeToneClass(item)"
                data-test="exchange-line-note"
              >
                {{ note }}
              </span>
            </span>
          </button>
            <!-- Beside the name and code, centred on both. -->
            <!-- A season is just its icon (the name on hover); any
                 other option keeps its name. -->
            <k-icon
              v-if="item.saleOption && saleOptionIcon(item.saleOption)"
              class="invoice-item-sale-option"
              :color="saleOptionIcon(item.saleOption)!.color"
              :icon="saleOptionIcon(item.saleOption)!.icon"
              size="22"
              :title="item.saleOption"
            />
            <span
              v-else-if="item.saleOption"
              class="invoice-item-sale-option text-body-2 font-weight-bold"
              data-test="line-sale-option"
            >{{ item.saleOption }}</span>
            <!-- central set this line's price, discount or deal from its live
                 cart view; it stays as central set it. -->
            <k-chip
              v-if="item.remote"
              class="invoice-item-sale-option"
              color="primary"
              label
              size="x-small"
              :title="remoteTitle(item)"
              variant="text"
            >
              <k-icon class="me-1" icon="mdi-lock" size="12" />
              central
            </k-chip>
            <!-- The line's deal in short ("B2G1"), and how many of its
                 units it gives free; the deal's full name shows on hover. -->
            <k-chip
              v-if="dealFor(item)"
              class="invoice-item-sale-option"
              :color="dealFor(item)!.freeQty ? 'success' : dealFor(item)!.discountCents ? 'deep-purple' : undefined"
              label
              size="x-small"
              :title="`${dealFor(item)!.name} · ${dealChipText(item)}`"
              :variant="dealFor(item)!.discountCents ? 'flat' : 'outlined'"
              @click="onDealChipClick($event, item)"
            >
              <span class="invoice-deal-chip-text">
                <span>{{ dealChipLines(item)[0] }}</span>
                <span v-if="dealChipLines(item)[1]" class="invoice-deal-chip-sub">{{ dealChipLines(item)[1] }}</span>
              </span>
            </k-chip>
            <!-- An unknown item taken out of the deal; tap to pick one. -->
            <k-chip
              v-else-if="unknownDealFor(item) === 'none'"
              class="invoice-item-sale-option"
              color="grey"
              label
              size="x-small"
              :title="t('No deal · tap to change')"
              variant="outlined"
              @click="onDealChipClick($event, item)"
            >
              <k-icon class="me-1" icon="mdi-tag-off-outline" size="14" />
              <span class="invoice-deal-chip-text">
                <span>{{ t("No deal") }}</span>
              </span>
            </k-chip>
            <!-- The deal a salesperson turned off on this line; tap to give it back. -->
            <k-chip
              v-else-if="offDealFor(item)"
              class="invoice-item-sale-option"
              color="grey"
              label
              size="x-small"
              :title="t('{name} turned off', { name: offDealFor(item) })"
              variant="outlined"
              @click="onDealChipClick($event, item)"
            >
              <k-icon class="me-1" icon="mdi-tag-off-outline" size="14" />
              <span class="invoice-deal-chip-text">
                <span class="text-decoration-line-through">{{ offDealParts(item)[0] }}</span>
                <span class="invoice-deal-chip-sub">{{ offDealParts(item)[1] }}</span>
              </span>
            </k-chip>
          </div>
        </template>
        <template #append>
          <div class="invoice-item-actions d-flex align-center">
            <div class="invoice-qty-control">
              <NumberPadMenu
                :ref="(element) => setFieldRef(index, 'qty', element)"
                :model-value="item.qty"
                :disabled="readonly || item.locked || item.qty < 0"
                :min="1"
                :max="999"
                :aria-label="t('Edit item quantity')"
                :title="t('Quantity')"
                :prefix="t('Qty')"
                :keyboard-mode="keyboardMode"
                @update:model-value="(value) => setQuantity(item, Number(value))"
                @navigate="(direction) => moveVertical(index, 'qty', direction)"
                @navigate-h="(direction) => moveHorizontal(index, 'qty', direction)"
              />
            </div>
            <div v-if="anyDiscountEditable" class="invoice-discount-control">
              <NumberPadMenu
                v-if="canEditDiscount(item)"
                :ref="(element) => setFieldRef(index, 'discount', element)"
                :model-value="item.discount"
                :aria-label="t('Item discount percentage')"
                :title="t('Discount')"
                :min="0"
                :max="100"
                suffix="%"
                tone="error"
                :keyboard-mode="keyboardMode"
                @update:model-value="(value) => setDraftDiscount(item, value)"
                @commit="persistDiscount(item)"
                @navigate="(direction) => moveFromDiscount(item, index, direction)"
                @navigate-h="(direction) => moveFromDiscountH(item, index, direction)"
              />
            </div>
            <NumberPadMenu
              v-if="canEditPrice(item)"
              :ref="(element) => setFieldRef(index, 'price', element)"
              :model-value="
                (priceChangeMode === 'discount' && !isUnknownItem(item) ? effectiveUnitPrice(item) : item.price).toFixed(2)
              "
              allow-decimal
              :aria-label="t('Set custom item price')"
              :title="t('Price')"
              :min="0.01"
              :max="999999.99"
              :max-length="9"
              prefix="$"
              :keyboard-mode="keyboardMode"
              @update:model-value="(value) => setDraftPrice(item, value)"
              @navigate="(direction) => moveVertical(index, 'price', direction)"
              @navigate-h="(direction) => moveHorizontal(index, 'price', direction)"
            >
              <template
                #activator="{
                  props: activatorProps,
                  setRef,
                  onKeydown,
                  onFocus,
                  onBlur,
                  onClick,
                  keyboardMode: fieldKeyboardMode,
                }"
              >
                <button
                  v-bind="activatorProps"
                  :ref="setRef"
                  class="invoice-price-editor invoice-price-control d-flex flex-column align-center"
                  :class="{ 'invoice-price-editor--keyboard': fieldKeyboardMode }"
                  type="button"
                  :aria-label="t('Set custom item price')"
                  :title="t('Set custom item price')"
                  @click="onClick"
                  @keydown="onKeydown"
                  @focus="onFocus"
                  @blur="onBlur"
                >
                  <span class="invoice-price-value">
                    <k-icon
                      v-if="item.priceListOverridden"
                      icon="mdi-star"
                      color="amber-darken-2"
                      size="20"
                      :title="item.priceListName ? t('Price from list: {name}', { name: item.priceListName }) : t('List price')"
                    />
                    <span class="invoice-price-values">
                      <span class="text-caption text-medium-emphasis">${{ shortPrice(item.price) }}</span>
                      <span class="text-caption font-weight-bold" :class="exchangeToneClass(item)">{{ lineAmountText(item) }}</span>
                    </span>
                    <span v-if="showDiscountChips" class="invoice-price-discount">
                      <k-chip
                        v-if="canToggleDiscount(item) && chipDiscount(item)"
                        :color="discountStruck(item) ? 'grey' : 'error'"
                        density="comfortable"
                        label
                        size="x-small"
                        :variant="discountStruck(item) ? 'outlined' : 'text'"
                        @click="onDiscountChipClick($event, item)"
                      >
                        <k-icon v-if="discountStruck(item)" class="me-1" icon="mdi-tag-off-outline" size="10" />
                        <span :class="{ 'text-decoration-line-through': discountStruck(item) }">-{{ chipDiscount(item) }}%</span>
                      </k-chip>
                    </span>
                  </span>
                </button>
              </template>
            </NumberPadMenu>
            <div v-else class="invoice-price-control d-flex flex-column align-center">
              <span class="invoice-price-value">
                <k-icon
                  v-if="item.priceListOverridden"
                  icon="mdi-star"
                  color="amber-darken-2"
                  size="20"
                  :title="item.priceListName ? t('Price from list: {name}', { name: item.priceListName }) : t('List price')"
                />
                <span class="invoice-price-values">
                  <span class="text-caption text-medium-emphasis">${{ shortPrice(item.price) }}</span>
                  <span class="text-caption font-weight-bold" :class="exchangeToneClass(item)">{{ lineAmountText(item) }}</span>
                </span>
                <!-- The discount as a chip to the right of both prices,
                     centred on them. While any line has one, the slot is
                     there (empty) on every line so the prices line up. -->
                <span v-if="showDiscountChips" class="invoice-price-discount">
                  <k-chip
                    v-if="chipDiscount(item) && !discountEditable(item)"
                    :color="discountStruck(item) ? 'grey' : 'error'"
                    density="comfortable"
                    label
                    size="x-small"
                    :variant="discountStruck(item) ? 'outlined' : 'text'"
                    :title="
                      replacedFor(item)
                        ? t('Not with the invoice deal')
                        : item.discountOff
                        ? t('Discount turned off')
                        : item.discountListName
                          ? t('Discount from list: {name}', { name: item.discountListName })
                          : undefined
                    "
                    @click="onDiscountChipClick($event, item)"
                  >
                    <k-icon v-if="discountStruck(item)" class="me-1" icon="mdi-tag-off-outline" size="10" />
                    <span :class="{ 'text-decoration-line-through': discountStruck(item) }">-{{ chipDiscount(item) }}%</span>
                    <k-icon
                      v-if="item.discountListOverridden"
                      class="ms-1"
                      icon="mdi-star"
                      color="amber-darken-2"
                      size="10"
                    />
                  </k-chip>
                </span>
              </span>
            </div>
            <div class="invoice-delete-control">
              <!-- A returned line in an exchange can't be edited, but it can be
                   taken out when the customer keeps that item after all. -->
              <k-btn v-if="!readonly" icon variant="text" size="32" @click="removeItem(item)">
                <k-icon icon="mdi-delete" size="18" color="grey" />
              </k-btn>
            </div>
          </div>
        </template>
      </k-list-item>
    </div>

    <k-dialog v-model="toggleDialog" width="420" @after-leave="toggleItem = null">
      <k-card v-if="toggleItem">
        <k-card-title class="text-wrap">
          {{ toggleIsOff ? `Give the ${toggleKind} back?` : `Turn the ${toggleKind} off?` }}
        </k-card-title>
        <k-card-text>
          <div class="text-body-1">
            {{ toggleIsOff ? t("Give back") : t("Remove") }}
            <strong>{{ toggleName }}</strong>
            {{ toggleIsOff ? t("on") : t("from") }} {{ toggleItem.name }} ?
          </div>
        </k-card-text>
        <k-card-actions>
          <k-spacer />
          <k-btn variant="text" @click="toggleDialog = false">{{ t("Cancel") }}</k-btn>
          <k-btn
            :color="toggleIsOff ? 'primary' : 'red'"
            variant="flat"
            @click="confirmToggle"
          >
            {{ toggleIsOff ? (toggleKind === "discount" ? t("Give the discount") : t("Give the deal")) : t("Turn off") }}
          </k-btn>
        </k-card-actions>
      </k-card>
    </k-dialog>

    <!-- An unknown item's deal: one of three, always. -->
    <k-dialog v-model="unknownDealDialog" width="440" @after-leave="unknownDealItem = null">
      <k-card v-if="unknownDealItem">
        <k-card-title class="text-wrap">Deal for {{ unknownDealItem.name }}</k-card-title>
        <k-card-text>
          <div v-if="hasTypedDiscount(unknownDealItem)" class="text-body-2 text-medium-emphasis mb-3">
            Picking a deal removes the {{ unknownDealItem.discount }}% discount typed on this item.
          </div>
          <div class="unknown-deal-choices">
            <k-btn
              v-for="choice in unknownDealItemChoices"
              :key="choice.value"
              block
              class="unknown-deal-choice"
              :color="unknownDealFor(unknownDealItem) === choice.value ? 'primary' : undefined"
              :variant="unknownDealFor(unknownDealItem) === choice.value ? 'flat' : 'outlined'"
              @click="pickUnknownDeal(choice.value)"
            >
              <span class="unknown-deal-choice-text">
                <span class="font-weight-medium">{{ choice.title }}</span>
                <span class="text-caption">{{ choice.subtitle }}</span>
              </span>
            </k-btn>
          </div>
        </k-card-text>
        <k-card-actions>
          <k-spacer />
          <k-btn variant="text" @click="unknownDealDialog = false">{{ t("Cancel") }}</k-btn>
        </k-card-actions>
      </k-card>
    </k-dialog>

    <k-dialog
      v-model="detailsDialog"
      width="600"
      height="640"
      @after-leave="detailItem = null"
    >
      <k-card v-if="detailItem">
        <k-card-title class="d-flex align-center">
          <div class="min-width-0">
            <div class="text-subtitle-1 text-truncate">{{ detailItem.name }}</div>
            <div class="text-caption text-medium-emphasis">{{ detailItem.code }}</div>
          </div>
          <k-spacer />
          <k-btn
            icon="mdi-close"
            variant="text"
            :aria-label="t('Close item details')"
            @click="detailsDialog = false"
          />
        </k-card-title>
        <k-card-text class="invoice-item-details-content">
          <!-- Who sold this line: a plain dropdown of names. "Invoice
               salesperson" hands the line back to whoever the invoice is under. -->
          <div class="line-salesperson" data-test="line-salesperson">
            <div class="invoice-units-title">{{ t("Sold by") }}</div>
            <k-select
              class="line-salesperson-select"
              :model-value="Number(detailItem.salespersonId || 0)"
              :items="lineSalespersonOptions"
              item-title="title"
              item-value="value"
              variant="outlined"
              density="comfortable"
              hide-details
              @update:model-value="(value: unknown) => pickLineSalesperson(Number(value ?? 0))"
            />
          </div>
          <!-- The note: tapping it opens the on-screen keyboard below. -->
          <div class="line-note" :class="{ 'line-note--focused': noteFocused }">
            <div class="line-note-head">
              <k-icon icon="mdi-note-text-outline" size="18" />
              <span class="line-note-title">{{ t("Note") }}</span>
              <k-spacer />
              <span class="line-note-count">{{ (detailItem.note ?? "").length }} / {{ NOTE_MAX }}</span>
            </div>
            <textarea
              ref="noteField"
              v-model="detailItem.note"
              class="line-note-input"
              data-test="line-note"
              :placeholder="t('Add a note about this item')"
              rows="3"
              :maxlength="NOTE_MAX"
              @focus="noteFocused = true"
              @blur="noteFocused = false"
            />
          </div>
          <div class="invoice-units-title">{{ t("Units") }}</div>
          <div class="invoice-unit-lines">
            <div
              v-for="unitIndex in detailUnitCount(detailItem)"
              :key="unitIndex"
              class="invoice-unit-line d-flex align-center ga-2"
            >
              <span class="text-caption text-medium-emphasis">Unit {{ unitIndex }}</span>
              <k-spacer />
              <NumberPadMenu
                v-if="canEditUnitDiscount(detailItem)"
                :ref="(element) => setUnitFieldRef(unitIndex - 1, 'discount', element)"
                :model-value="unitDiscount(detailItem, unitIndex - 1)"
                :aria-label="`Set discount for unit ${unitIndex}`"
                :title="`Unit ${unitIndex} discount`"
                :min="0"
                :max="100"
                suffix="%"
                tone="error"
                :keyboard-mode="keyboardMode"
                @update:model-value="(value) => setUnitDiscount(detailItem!, unitIndex - 1, value)"
                @navigate="(direction) => moveUnit(unitIndex - 1, 'discount', direction)"
                @navigate-h="(direction) => moveUnitH(unitIndex - 1, 'discount', direction)"
              />
              <span v-else class="text-caption text-red me-3">
                -{{ unitDiscount(detailItem, unitIndex - 1) }}%
              </span>
              <NumberPadMenu
                v-if="canEditUnitPrice(detailItem)"
                :ref="(element) => setUnitFieldRef(unitIndex - 1, 'price', element)"
                :model-value="
                  (priceChangeMode === 'discount'
                    ? effectiveUnitPriceAt(detailItem, unitIndex - 1)
                    : unitPrice(detailItem, unitIndex - 1)
                  ).toFixed(2)
                "
                allow-decimal
                :aria-label="`Set price for unit ${unitIndex}`"
                :title="`Unit ${unitIndex} price`"
                :min="0.01"
                :max="999999.99"
                :max-length="9"
                prefix="$"
                :keyboard-mode="keyboardMode"
                @update:model-value="(value) => setUnitPrice(detailItem!, unitIndex - 1, value)"
                @navigate="(direction) => moveUnit(unitIndex - 1, 'price', direction)"
                @navigate-h="(direction) => moveUnitH(unitIndex - 1, 'price', direction)"
              />
              <span v-else class="text-body-2 font-weight-medium">
                ${{
                  (priceChangeMode === "discount"
                    ? effectiveUnitPriceAt(detailItem, unitIndex - 1)
                    : unitPrice(detailItem, unitIndex - 1)
                  ).toFixed(2)
                }}
              </span>
            </div>
          </div>
        </k-card-text>
        <k-card-actions>
          <k-spacer />
          <k-btn color="primary" variant="flat" @click="detailsDialog = false">{{ t("Done") }}</k-btn>
        </k-card-actions>
      </k-card>
    </k-dialog>

    <!-- The note's keyboard: its own card floating over the bottom of the
         screen, above the dialog (which stays where it is), not inside it.
         Its close button puts it away, as tapping anywhere else does. -->
    <Teleport to="body">
      <div
        v-if="noteFocused && detailsDialog && detailItem"
        ref="noteKeyboardPanel"
        class="line-note-keyboard"
        :style="{ zIndex: noteKeyboardZ }"
        data-test="line-note-keyboard"
        @mousedown="keepFieldFocus"
      >
        <InlineKeyboard
          :model-value="detailItem.note ?? ''"
          layout="note"
          :max-length="NOTE_MAX"
          :input="noteField"
          @update:model-value="detailItem.note = $event"
        />
        <!-- The same Close button as the product search keyboard: red, with an X,
             at the bottom right. -->
        <k-btn
          class="line-note-keyboard-close"
          color="error"
          variant="flat"
          :aria-label="t('Close keyboard')"
          data-test="line-note-keyboard-close"
          @click="closeNoteKeyboard"
        >
          Close
        </k-btn>
      </div>
    </Teleport>
  </div>
</template>

<script lang="ts" setup>
import { t } from "@/i18n";
import {
  computed,
  inject,
  nextTick,
  onMounted,
  ref,
  watch,
  type ComponentPublicInstance,
  type Ref,
} from "vue";
import {
  ListCategoryIcons,
  ListSalespersons,
  UpdateProductDiscount,
} from "../../wailsjs/go/main/App";
import { onSalespersonsSynced } from "@/lib/salespersonsSync";
import { roundDiscountCents, normalizeRoundingMode } from "@/lib/money";
import {
  dealLineKey,
  dealsByLine,
  offDealsByLine,
  replacedDiscountsByLine,
  unknownDealChoices,
  unknownDealOptions,
  unknownDealsByLine,
  type DealLine,
  type UnknownDealChoice,
} from "@/lib/deals";
import { liveOverrideFor, liveOverrideTitle, type LiveCartLineOverride } from "@/lib/liveCart";
import { asReturnedLine } from "@/lib/exchangeReturns";
import {
  exchangeLineAt,
  returnedLineNotes,
  returnedLineTone,
  type ExchangeQuoteLine,
  type ExchangeQuoteResult,
} from "@/lib/exchangeQuote";
import { animationsEnabled } from "@/lib/display";
import NumberPadMenu from "@/components/NumberPadMenu.vue";
import type { Salesperson } from "@/composables/useSalesperson";
import ColorSwatch from "@/components/ColorSwatch.vue";
import InitialsAvatar from "@/components/InitialsAvatar.vue";
import { salespersonColor } from "@/lib/salespersonColor";
import InlineKeyboard from "@/components/InlineKeyboard.vue";
import { keepFieldFocus } from "@/lib/keepFocus";
import { nextZ } from "@/ui/overlay";

interface LineItem {
  name: string;
  code: string;
  barcode?: string;
  color?: string;
  size?: string;
  category: string;
  price: number;
  soldUnitPrice?: number;
  soldUnitDiscount?: number;
  unitPrices?: number[];
  unitDiscounts?: number[];
  discount: number;
  qty: number;
  salespersonId?: number;
  note?: string;
  priceListOverridden?: boolean;
  priceListName?: string;
  discountListOverridden?: boolean;
  discountListName?: string;
  // The sale option the cashier picked (Summer/Winter) for a product that
  // asks one; it decides the line's list discount. See home.vue
  // addProductToCart.
  saleOption?: string;
  // An unknown item line's own id, so its picture follows it (home.vue
  // unknownUnits).
  unknownRef?: string;
  // The barcode scanned for an unknown item the catalog didn't know; central
  // makes the product under it (home.vue onUnknownAdd).
  unknownBarcode?: string;
  // The deal the salesperson picked for an unknown item line; unset is the
  // till's default (the shop's deal).
  unknownDeal?: UnknownDealChoice;
  saleOptions?: { name: string; discount: number; discountListName?: string }[];
  // The catalog/list price captured when the line was added, before any
  // manual edit. Used as the fixed reference point in "discount" price
  // change mode, where a price edit is expressed as a discount off this
  // value rather than as a new base price.
  originalPrice?: number;
  // The list discount captured with originalPrice; a line still carrying both
  // untouched can follow a list change (applyListPricing).
  originalDiscount?: number;
  // The salesperson turned the line's list discount off for this sale
  // (discount_toggle); discount is 0 meanwhile and originalDiscount is what
  // turning it back on gives.
  discountOff?: boolean;
  // The salesperson turned the line's deal off (deal_toggle): it counts
  // towards no deal in this sale.
  dealOff?: boolean;
  // Locks just this line, independent of the component-level `readonly`
  // prop - used by exchange mode, where returned (negative-qty) lines stay
  // locked while replacement lines scanned afterward are fully editable.
  locked?: boolean;
  // Central priced this line from its live cart (live_cart.go): what it set,
  // and the line's own price and discount to go back to when central lifts it.
  // The till applies central's values itself; nothing here can be edited.
  remote?: RemoteLine;
}

interface RemoteLine {
  priceCents?: number | null;
  discount?: number | null;
  noDeal?: boolean;
  // An unknown item's deal choice from central; the till prices it, the cart
  // only shows it.
  unknownDeal?: string;
  prevPrice: number;
  prevDiscount: number;
}

const emit = defineEmits<{
  "discount-error": [message: string];
  "discount-saved": [code: string, discount: number];
}>();
const props = defineProps<{
  roundingMode?: string;
  readonly?: boolean;
  customDiscountsEnabled?: boolean;
  customPricesEnabled?: boolean;
  // When restricted, price/discount are editable only on lines whose code is
  // in priceEditCodes (lowercased by the caller).
  priceEditRestricted?: boolean;
  priceEditCodes?: string[];
  // Barcode of the "Unknown item" product (central's branch setting).
  unknownBarcode?: string;
  perUnitPricesEnabled?: boolean;
  // "discount" (default): editing price or discount recomputes the other
  // from the line's original price, so a price change is always expressed
  // as a discount. "override": price and discount are edited independently.
  priceChangeMode?: "override" | "discount";
  // The quote's priced lines; a sold line on a deal is marked from them.
  dealLines?: DealLine[];
  // In an exchange, the backend's exchange quote: each line shows the
  // amount it priced, so the lines add up to the total. While the quote is
  // for another cart (being re-priced) a line shows "…", never a guess.
  exchangeMode?: boolean;
  exchangeQuote?: ExchangeQuoteResult | null;
  // When true, clicking a line's qty/discount/price focuses it instead of
  // opening the number-pad popup, and arrow keys move focus between fields.
  keyboardMode?: boolean;
  // A salesperson may turn a line's list discount off and on, with a
  // confirmation, but never change it (central's discount_toggle).
  discountToggleEnabled?: boolean;
  // The same for a line's deal (central's deal_toggle).
  dealToggleEnabled?: boolean;
  // With the toggle on, new lines start with their discount off.
  discountDefaultOff?: boolean;
  // A typed discount is saved on its product and given to the next piece
  // scanned (central's remember_item_discounts). Off: it stays on its line.
  rememberDiscounts?: boolean;
}>();
const readonly = computed(() => props.readonly ?? false);
const customDiscountsEnabled = computed(() => props.customDiscountsEnabled ?? false);
const customPricesEnabled = computed(() => props.customPricesEnabled ?? false);
const perUnitPricesEnabled = computed(() => props.perUnitPricesEnabled ?? false);
const priceChangeMode = computed(() => props.priceChangeMode ?? "discount");
const keyboardMode = computed(() => props.keyboardMode ?? false);

function effectiveUnitPrice(item: LineItem): number {
  const discount = Math.min(100, Math.max(0, Number(item.discount) || 0));
  return Math.round(item.price * (1 - discount / 100) * 100) / 100;
}

function effectiveUnitPriceAt(item: LineItem, index: number): number {
  const price = unitPrice(item, index);
  const discount = Math.min(100, Math.max(0, Number(unitDiscount(item, index)) || 0));
  return Math.round(price * (1 - discount / 100) * 100) / 100;
}

const dealsByCartLine = computed(() => dealsByLine(props.dealLines ?? []));
const offDealsByCartLine = computed(() => offDealsByLine(props.dealLines ?? []));
const replacedByCartLine = computed(() => replacedDiscountsByLine(props.dealLines ?? []));

// The percent a sold line goes without because the sale's invoice deal
// replaces item discounts; the line is shown at no discount, its chip struck.
function replacedFor(item: LineItem): number {
  if (item.qty <= 0) return 0;
  return replacedByCartLine.value.get(dealLineKey(item)) ?? 0;
}

// The chip reads as given up: turned off, or replaced by the invoice deal.
function discountStruck(item: LineItem): boolean {
  return Boolean(item.discountOff) || replacedFor(item) > 0;
}
const unknownDealsByCartLine = computed(() => unknownDealsByLine(props.dealLines ?? []));

// The deal choice in force on an unknown item line, as the quote priced it;
// undefined on other lines, and when the till has no deal to offer.
function unknownDealFor(item: LineItem): UnknownDealChoice | undefined {
  if (!isUnknownItem(item) || item.qty <= 0) return undefined;
  return unknownDealsByCartLine.value.get(dealLineKey(item));
}

function canPickUnknownDeal(item: LineItem): boolean {
  return !readonly.value && !item.locked && !item.remote && item.qty > 0 && unknownDealFor(item) !== undefined;
}

function hasTypedDiscount(item: LineItem): boolean {
  return (item.unitDiscounts ?? [item.discount]).some((d) => Number(d) > 0);
}

const unknownDealDialog = ref(false);
const unknownDealItem = ref<LineItem | null>(null);
// The picker names the deal the till would put this line on.
const unknownDealItemChoices = computed(() => {
  const item = unknownDealItem.value;
  const quoted = item && (props.dealLines ?? []).find((line) => dealLineKey(line) === dealLineKey(item));
  return quoted?.unknownDealLabel
    ? unknownDealOptions(quoted.unknownDealLabel, quoted.unknownDealName || quoted.unknownDealLabel)
    : unknownDealChoices;
});

watch(unknownDealDialog, (open) => {
  if (dialogOpen) dialogOpen.value = open;
});

function pickUnknownDeal(choice: UnknownDealChoice) {
  const item = unknownDealItem.value;
  if (item && canPickUnknownDeal(item)) {
    item.unknownDeal = choice;
    // A deal never stacks on another saving: picking one drops the typed
    // discount, or the backend would keep the line off the deal.
    if (choice !== "none" && hasTypedDiscount(item)) {
      const qty = Math.max(1, Math.trunc(item.qty));
      item.discount = 0;
      item.unitDiscounts = Array(qty).fill(0);
    }
  }
  unknownDealDialog.value = false;
}

// The deal a line gave up by having its deal turned off ("B2G1").
function offDealFor(item: LineItem): string | undefined {
  if (!item.dealOff || item.qty <= 0) return undefined;
  return offDealsByCartLine.value.get(dealLineKey(item));
}

// The percent the line's chip shows: what it gets, or with the discount
// turned off, what turning it back on gives.
function chipDiscount(item: LineItem): number {
  return item.discountOff ? Number(item.originalDiscount || 0) : Number(item.discount || 0);
}

function canToggleDiscount(item: LineItem): boolean {
  return (
    Boolean(props.discountToggleEnabled) &&
    !item.remote &&
    !readonly.value &&
    !item.locked &&
    item.qty > 0 &&
    !isUnknownItem(item) &&
    !discountEditable(item)
  );
}

function canToggleDeal(item: LineItem): boolean {
  return (
    Boolean(props.dealToggleEnabled) &&
    !item.remote &&
    !readonly.value &&
    !item.locked &&
    item.qty > 0 &&
    !isUnknownItem(item)
  );
}

const toggleDialog = ref(false);
const toggleItem = ref<LineItem | null>(null);
const toggleKind = ref<"discount" | "deal">("discount");
const toggleIsOff = computed(() =>
  Boolean(toggleKind.value === "deal" ? toggleItem.value?.dealOff : toggleItem.value?.discountOff),
);
const toggleName = computed(() => {
  const item = toggleItem.value;
  if (!item) return "";
  if (toggleKind.value === "discount") return t("the {value}% discount", { value: chipDiscount(item) });
  return t("the {deal} deal", { deal: `${(item.dealOff ? offDealFor(item) : dealFor(item)?.label) ?? ""}` });
});

watch(toggleDialog, (open) => {
  if (dialogOpen) dialogOpen.value = open;
});

// A chip tap asks to turn the discount (or deal) off or on; on a line that
// can't, the tap falls through to the line's details as before.
function askToggle(event: Event, item: LineItem, kind: "discount" | "deal") {
  event.stopPropagation();
  event.preventDefault();
  toggleKind.value = kind;
  toggleItem.value = item;
  toggleDialog.value = true;
}

function onDiscountChipClick(event: Event, item: LineItem) {
  if (canToggleDiscount(item)) askToggle(event, item, "discount");
}

function onDealChipClick(event: Event, item: LineItem) {
  if (canPickUnknownDeal(item)) {
    event.stopPropagation();
    event.preventDefault();
    unknownDealItem.value = item;
    unknownDealDialog.value = true;
    return;
  }
  if (canToggleDeal(item)) askToggle(event, item, "deal");
}

function setDiscountOff(item: LineItem, off: boolean) {
  const qty = Math.max(1, Math.trunc(item.qty));
  const discount = off ? 0 : Number(item.originalDiscount || 0);
  item.discountOff = off;
  item.discount = discount;
  item.unitDiscounts = Array(qty).fill(discount);
}

function confirmToggle() {
  const item = toggleItem.value;
  if (item && toggleKind.value === "discount" && canToggleDiscount(item)) setDiscountOff(item, !item.discountOff);
  if (item && toggleKind.value === "deal" && canToggleDeal(item)) item.dealOff = !item.dealOff;
  toggleDialog.value = false;
}

// Central turned a toggle off: every line gets its discount (or deal) back,
// since the till no longer accepts a line with it off.
watch(
  () => props.discountToggleEnabled,
  (enabled) => {
    if (enabled) return;
    for (const item of items.value) if (item.discountOff) setDiscountOff(item, false);
  },
);
watch(
  () => props.dealToggleEnabled,
  (enabled) => {
    if (enabled) return;
    for (const item of items.value) item.dealOff = false;
  },
);

// A returned line (qty < 0) in an exchange is never re-priced by a deal.
function dealFor(item: LineItem) {
  if (item.qty <= 0) return undefined;
  return dealsByCartLine.value.get(dealLineKey(item));
}

// The icon a season sale option shows instead of its name; other
// options have none and keep their text chip.
function saleOptionIcon(option: string): { icon: string; color: string } | undefined {
  switch (option.trim().toLowerCase()) {
    case "summer":
      return { icon: "mdi-weather-sunny", color: "amber-darken-2" };
    case "winter":
      return { icon: "mdi-snowflake", color: "blue-lighten-1" };
    case "spring":
      return { icon: "mdi-flower-tulip", color: "green-darken-2" };
  }
  return undefined;
}

// The deal chip on two short lines: the deal ("B2G1"), then what it gave
// this line, how many units are free or else what the fallback does
// ("else 30%"). The full terms are in the chip's hover title.
function dealChipLines(item: LineItem): [string, string] {
  const deal = dealFor(item);
  if (!deal) return ["", ""];
  const [head = "", fallback] = deal.label.split(" else ");
  if (deal.freeQty) return [head, t("{qty} free", { qty: deal.freeQty })];
  return [head, fallback ? t("else {fallback}", { fallback }) : ""];
}

// The off chip is as narrow as the live one: the short name on top, struck
// through, and the "else 30%" fallback (if any) with "off" underneath.
function offDealParts(item: LineItem): [string, string] {
  const [head = "", fallback] = (offDealFor(item) ?? "").split(" else ");
  return [head, fallback ? t("else {fallback} · off", { fallback }) : t("off")];
}

function dealChipText(item: LineItem): string {
  const deal = dealFor(item);
  if (!deal) return "";
  return deal.freeQty ? t("{label}, {qty} free", { label: deal.label, qty: deal.freeQty }) : deal.label;
}

function discountAmount(item: LineItem): number {
  return (itemGrossCents(item) - discountedItemCents(item)) / 100;
}

// A cart line's prices without trailing zeros: $7, $5.6, $5.65.
function shortPrice(value: number): string {
  return String(Number(Number(value || 0).toFixed(2)));
}

// "$8.8", or "−$8.8" for a returned line's credit.
function signedPrice(value: number): string {
  return value < 0 ? `−$${shortPrice(-value)}` : `$${shortPrice(value)}`;
}

function exchangeLineFor(item: LineItem): ExchangeQuoteLine | undefined {
  return exchangeLineAt(props.exchangeQuote, items.value, items.value.indexOf(item));
}

// The line's amount: in an exchange the quote's, as it will be charged
// (a returned line's credit after its discounts and any deal charged back);
// otherwise the line's own, with its deal off.
function lineAmountText(item: LineItem): string {
  if (props.exchangeMode) {
    const line = exchangeLineFor(item);
    return line ? signedPrice(line.lineTotalCents / 100) : "…";
  }
  return signedPrice(totalAfterDiscount(item));
}

// Orange for a returned line with a deal charged back, green for a free
// item's credit (lib/exchangeQuote.ts returnedLineTone).
function exchangeToneClass(item: LineItem): string {
  if (!props.exchangeMode || item.qty >= 0) return "";
  const line = exchangeLineFor(item);
  const tone = line ? returnedLineTone(line) : "";
  return tone ? `invoice-exchange-tone--${tone}` : "";
}

function exchangeNotesFor(item: LineItem): string[] {
  if (!props.exchangeMode || item.qty >= 0) return [];
  const line = exchangeLineFor(item);
  return line ? returnedLineNotes(line) : [];
}

// The deal's saving comes off here only for display; the quote is what
// charges it. A returned line (qty below zero) is a credit and stays
// negative; a sold line's deal can't take it below zero.
function totalAfterDiscount(item: LineItem): number {
  if (item.qty < 0) return discountedItemCents(item) / 100;
  const deal = dealFor(item);
  return Math.max(0, discountedItemCents(item) - (deal?.discountCents ?? 0)) / 100;
}

function itemGrossCents(item: LineItem): number {
  const qty = Math.max(0, Math.trunc(item.qty));
  if (item.qty < 0) return Math.round(item.price * 100) * Math.trunc(item.qty);
  ensureUnitPrices(item);
  return (item.unitPrices ?? [])
    .slice(0, qty)
    .reduce((sum, price) => sum + Math.round(price * 100), 0);
}

function itemGross(item: LineItem): number {
  return itemGrossCents(item) / 100;
}

function discountedItemCents(item: LineItem): number {
  if (item.qty < 0) {
    const gross = itemGrossCents(item);
    return (
      gross -
      roundDiscountCents(gross, item.discount, normalizeRoundingMode(props.roundingMode ?? ""))
    );
  }
  ensureUnitPrices(item);
  const groups = new Map<string, { gross: number; discount: number }>();
  for (let index = 0; index < Math.trunc(item.qty); index++) {
    const price = unitPrice(item, index);
    const discount = replacedFor(item) ? 0 : unitDiscount(item, index);
    const cents = Math.round(price * 100);
    const key = `${cents}:${discount}`;
    const group = groups.get(key) ?? { gross: 0, discount };
    group.gross += cents;
    groups.set(key, group);
  }
  let total = 0;
  for (const group of groups.values()) {
    total +=
      group.gross -
      roundDiscountCents(
        group.gross,
        group.discount,
        normalizeRoundingMode(props.roundingMode ?? ""),
      );
  }
  return total;
}

const categoryIcons = ref<Map<string, string>>(new Map());
const NOTE_MAX = 2000;
const noteField = ref<HTMLTextAreaElement | null>(null);
// The keyboard shows while the note is being typed in, and goes when the
// cashier taps anywhere else.
const noteFocused = ref(false);
const noteKeyboardPanel = ref<HTMLElement | null>(null);
const noteKeyboardZ = ref(2000);
watch(noteFocused, (focused) => {
  if (focused) noteKeyboardZ.value = nextZ();
});
// The keyboard's close button: the note stops being typed in, so it goes.
function closeNoteKeyboard() {
  noteField.value?.blur();
  noteFocused.value = false;
}
const salespersons = ref<Salesperson[]>([]);
// The salesperson a line was set to, when it isn't the invoice's own; null for a
// line that follows the invoice.
function lineSalesperson(item: LineItem): { id: number; fullName: string } | null {
  const id = Number(item.salespersonId || 0);
  if (!id) return null;
  return salespersons.value.find((person) => person.id === id) ?? { id, fullName: t("Former salesman") };
}
// The person picked for the open line, or null when it follows the invoice.
const detailSalesperson = computed(() => {
  const id = Number(detailItem.value?.salespersonId || 0);
  if (!id) return null;
  return salespersons.value.find((person) => person.id === id) ?? { id, fullName: t("Former salesman") };
});
// The dropdown's choices: the invoice's salesperson first, then everyone who
// sells, plus a former salesperson the line still points at.
const lineSalespersonOptions = computed(() => {
  const options = [{ title: t("Invoice salesman"), value: 0 }, ...salespersons.value.map((p) => ({ title: p.fullName, value: p.id }))];
  const current = detailSalesperson.value;
  if (current && !salespersons.value.some((p) => p.id === current.id)) options.push({ title: current.fullName, value: current.id });
  return options;
});
function pickLineSalesperson(id: number) {
  if (detailItem.value) detailItem.value.salespersonId = id;
}

function iconFor(category: string): string {
  return categoryIcons.value.get(category) || "mdi-cart-outline";
}

const items = ref<LineItem[]>([]);
// Newest line on top. `items` itself stays in scan order (that's what the
// receipt, holds and the backend see); only the on-screen list is reversed,
// so row indexes in the template and keyboard navigation are display indexes.
const displayItems = computed(() => [...items.value].reverse());
const savedDiscounts = new Map<string, number>();
const pendingDiscounts = new Map<string, Promise<boolean>>();
type FieldColumn = "qty" | "discount" | "price";
const fieldRefs = new Map<string, { focus: () => void }>();
const invoiceScroll = ref<HTMLElement | null>(null);
const detailsDialog = ref(false);
const detailItem = ref<LineItem | null>(null);
const dialogOpen = inject<Ref<boolean> | null>("dialogOpen", null);

watch(detailsDialog, (open) => {
  if (!open) noteFocused.value = false;
  if (dialogOpen) dialogOpen.value = open;
});

onMounted(async () => {
  try {
    const entries = (await ListCategoryIcons()) as { icon: string; categories: string }[];
    const map = new Map<string, string>();
    for (const row of entries) {
      for (const cat of row.categories.split(",")) {
        map.set(cat.trim(), row.icon);
      }
    }
    categoryIcons.value = map;
  } catch {}
  await loadSalespersons();
});

async function loadSalespersons() {
  try {
    // Staff who only punch attendance (isSalesperson off in central) don't sell,
    // and the till's own leftovers aren't offered once central manages the staff.
    salespersons.value = ((await ListSalespersons()) as Salesperson[])
      .filter((s: any) => s.isSalesperson !== false && s.isCurrent !== false)
      .sort((a, b) => a.fullName.localeCompare(b.fullName, undefined, { sensitivity: "base" }));
  } catch {}
}
onSalespersonsSynced(loadSalespersons);

function setQuantity(item: LineItem, value: number) {
  const qty = Math.max(1, Math.trunc(value));
  ensureUnitPrices(item);
  while ((item.unitPrices?.length ?? 0) < qty) item.unitPrices?.push(item.price);
  while ((item.unitDiscounts?.length ?? 0) < qty) item.unitDiscounts?.push(item.discount);
  item.unitPrices = item.unitPrices?.slice(0, qty);
  item.unitDiscounts = item.unitDiscounts?.slice(0, qty);
  item.qty = qty;
}

function removeItem(item: LineItem) {
  // Filter by object identity, not barcode/code - a locked returned line and
  // an unlocked replacement line can share the same barcode in exchange
  // mode, and removing "the" line by barcode would take out both.
  items.value = items.value.filter((i) => i !== item);
}

// Whether the cashier changed this line's discount, on the line or on any of
// its units. A discount turned off or set by central isn't one.
function isHandDiscounted(item: LineItem): boolean {
  if (item.remote || item.discountOff || item.originalDiscount === undefined) return false;
  const listed = Number(item.originalDiscount);
  return [item.discount, ...(item.unitDiscounts ?? [])].some((d) => Number(d) !== listed);
}

// "25%, 10%" when a sold line's pieces have different discounts, else "".
function mixedDiscounts(item: LineItem): string {
  const units = (item.unitDiscounts ?? []).slice(0, Math.max(0, Math.trunc(item.qty)));
  if (new Set(units.map(Number)).size < 2) return "";
  return units.map((d) => `${Number(d)}%`).join(", ");
}

function addItem(item: LineItem) {
  // A locked line (e.g. a returned line in exchange mode) is never a merge
  // target - scanning the same product as a replacement must add a
  // separate, editable line rather than incrementing the locked line's qty
  // (which would silently net a -1 return back toward 0).
  // Each unknown item added is its own line, even at the same price as
  // another: a line is one item, pictured once whatever its qty.
  const existing = isUnknownItem(item)
    ? undefined
    : items.value.find(
        (i) =>
          !i.locked &&
          ((item.barcode && i.barcode === item.barcode) || (!item.barcode && i.code === item.code)) &&
          // A summer and a winter unit of one barcode are discounted
          // differently, so each option is its own line.
          (i.saleOption ?? "") === (item.saleOption ?? "")
      );
  if (existing) {
    ensureUnitPrices(existing);
    existing.unitPrices?.push(existing.price);
    // A typed discount stays on the pieces it was typed for: unless central
    // says to remember it, this piece comes in at the list's.
    const fresh = !props.rememberDiscounts && isHandDiscounted(existing);
    existing.unitDiscounts?.push(fresh ? Number(item.discount || 0) : existing.discount);
    existing.qty++;
  } else {
    // The discount is what the active lists give the product right now (the
    // backend quote prices from them too). A remembered per-code value must
    // not win here: one saved while the product had no discount would hide
    // a later list discount on the line while the total still applied it.
    const discount = Number(item.discount || 0);
    if (!item.saleOption) savedDiscounts.set(item.code, discount);
    const price = Number(item.price);
    const qty = Math.max(1, Math.trunc(Number(item.qty || 1)));
    const unitPrices =
      Array.isArray(item.unitPrices) && item.unitPrices.length === qty
        ? item.unitPrices.map(Number)
        : Array(qty).fill(price);
    const unitDiscounts =
      Array.isArray(item.unitDiscounts) && item.unitDiscounts.length === qty
        ? item.unitDiscounts.map(Number)
        : Array(qty).fill(discount);
    const line: LineItem = {
      ...item,
      discount,
      price,
      qty,
      note: item.note ?? "",
      unitPrices,
      unitDiscounts,
      originalPrice: item.originalPrice ?? price,
      originalDiscount: item.originalDiscount ?? Number(item.discount || 0),
    };
    if (item.discountOff === undefined && props.discountDefaultOff && canToggleDiscount(line)) {
      setDiscountOff(line, true);
    }
    items.value.push(line);
  }
}

// Follows a price/discount list change on lines already in the cart: a line
// nobody edited (price, discount and every unit still as listed) takes the
// new list price and discount; an edited line keeps what the cashier set.
// Returns the names of the lines that changed.
function applyListPricing(rows: any[]): string[] {
  const changed: string[] = [];
  for (const item of items.value) {
    if (item.locked || item.remote || !(item.qty > 0) || isUnknownItem(item)) continue;
    const row = rows.find((r) => r.barcode === item.barcode);
    const price = Number(row?.price);
    if (!row || !(price > 0)) continue;
    // An option line follows its option's discount (see productMap's
    // saleOptions), not the product's plain one.
    const option = item.saleOption
      ? (row.saleOptions ?? []).find((o: any) => o.name === item.saleOption)
      : undefined;
    const discount = Math.trunc(Number((option ?? row).discount || 0));
    const listedPrice = Number(item.originalPrice ?? item.price);
    // A line with its discount turned off carries 0 and keeps it off.
    const listedDiscount = item.discountOff ? 0 : Number(item.originalDiscount ?? 0);
    const untouched =
      Math.abs(Number(item.price) - listedPrice) < 0.005 &&
      Number(item.discount) === listedDiscount &&
      (item.unitPrices ?? []).every((p) => Math.abs(Number(p) - listedPrice) < 0.005) &&
      (item.unitDiscounts ?? []).every((d) => Number(d) === listedDiscount);
    const charged = item.discountOff ? 0 : discount;
    if (
      !untouched ||
      (Math.abs(price - listedPrice) < 0.005 && discount === Number(item.originalDiscount ?? 0))
    )
      continue;
    const qty = Math.max(1, Math.trunc(item.qty));
    item.price = price;
    item.discount = charged;
    item.originalPrice = price;
    item.originalDiscount = discount;
    item.unitPrices = Array(qty).fill(price);
    item.unitDiscounts = Array(qty).fill(charged);
    item.priceListOverridden = Boolean(row.priceListOverridden);
    item.priceListName = row.priceListName || "";
    item.discountListOverridden = Boolean(row.discountListOverridden);
    item.discountListName = (option ?? row).discountListName || "";
    if (!item.saleOption) savedDiscounts.set(item.code, discount);
    changed.push(item.name);
  }
  return changed;
}

function addExchangeItems(returned: LineItem[], replacements: LineItem[]) {
  items.value = [
    // Built as the "Returned items" picker builds one (lib/exchangeReturns.ts).
    ...returned.map((item) => asReturnedLine(item as any) as LineItem),
    ...replacements.map((item) => ({
      ...item,
      price: Number(item.price),
      qty: Number(item.qty || 1),
      unitPrices: Array(Math.max(1, Math.trunc(Number(item.qty || 1)))).fill(Number(item.price)),
      unitDiscounts: Array(Math.max(1, Math.trunc(Number(item.qty || 1)))).fill(
        Number(item.discount || 0),
      ),
      locked: false,
      originalPrice: Number(item.originalPrice ?? item.price),
    })),
  ];
}

function clearItems() {
  items.value = [];
  detailsDialog.value = false;
  detailItem.value = null;
}

// The "Unknown item" placeholder: its price is whatever was typed for it, one
// per unit, and can be retyped from the price cell's pad.
function isUnknownItem(item: LineItem): boolean {
  return item.barcode === (props.unknownBarcode || "UNKNOWN");
}

function codeAllowsPriceEdit(item: LineItem): boolean {
  if (isUnknownItem(item)) return false;
  if (!props.priceEditRestricted) return true;
  return (props.priceEditCodes ?? []).includes((item.code ?? "").trim().toLowerCase());
}

function canEditPrice(item: LineItem): boolean {
  // An unknown item's price is whatever is typed for it, so it can be retyped
  // whether or not the branch allows custom prices (the till accepts a typed
  // price for it regardless). Any other line follows the custom-price setting.
  const allowed = isUnknownItem(item) || (customPricesEnabled.value && codeAllowsPriceEdit(item));
  return allowed && !item.remote && !readonly.value && !item.locked && item.qty > 0;
}

// Whether a line's discount can be typed in: it follows the branch's
// custom-discount setting, and its price-edit codes for anything but an unknown
// item, which has no code of its own.
function discountEditable(item: LineItem): boolean {
  if (item.remote) return false;
  if (isUnknownItem(item)) return customDiscountsEnabled.value;
  return customDiscountsEnabled.value && codeAllowsPriceEdit(item);
}

// Whether any line shows its discount as a chip beside the price. Without
// one, the chip slot is left out so the price doesn't carry empty room.
const showDiscountChips = computed(() =>
  items.value.some((item) => chipDiscount(item) && !discountEditable(item)),
);
// The discount column only takes room while some line can edit one.
const anyDiscountEditable = computed(() => items.value.some((item) => canEditDiscount(item)));

function canEditDiscount(item: LineItem): boolean {
  return discountEditable(item) && !readonly.value && !item.locked && item.qty > 0;
}

function canEditUnitPrice(item: LineItem): boolean {
  return (
    item.qty > 0 &&
    (perUnitPricesEnabled.value || customPricesEnabled.value) &&
    !item.remote &&
    codeAllowsPriceEdit(item) &&
    !readonly.value &&
    !item.locked
  );
}

function canEditUnitDiscount(item: LineItem): boolean {
  return (
    item.qty > 0 &&
    (perUnitPricesEnabled.value || customDiscountsEnabled.value) &&
    !item.remote &&
    codeAllowsPriceEdit(item) &&
    !readonly.value &&
    !item.locked
  );
}

function openDetails(item: LineItem) {
  ensureUnitPrices(item);
  item.note ??= "";
  detailItem.value = item;
  detailsDialog.value = true;
}

function detailUnitCount(item: LineItem): number {
  return Math.max(1, Math.abs(Math.trunc(item.qty)));
}

function ensureUnitPrices(item: LineItem) {
  if (item.qty < 0) return;
  const qty = Math.max(1, Math.trunc(item.qty));
  if (!Array.isArray(item.unitPrices)) item.unitPrices = [];
  if (!Array.isArray(item.unitDiscounts)) item.unitDiscounts = [];
  while (item.unitPrices.length < qty) item.unitPrices.push(item.price);
  while (item.unitDiscounts.length < qty) item.unitDiscounts.push(item.discount);
  if (item.unitPrices.length > qty) item.unitPrices = item.unitPrices.slice(0, qty);
  if (item.unitDiscounts.length > qty) item.unitDiscounts = item.unitDiscounts.slice(0, qty);
}

function unitPrice(item: LineItem, index: number): number {
  if (item.qty < 0) return Number(item.soldUnitPrice ?? item.price);
  ensureUnitPrices(item);
  return Number(item.unitPrices?.[index] ?? item.price);
}

function unitDiscount(item: LineItem, index: number): number {
  if (item.qty < 0) return Number(item.soldUnitDiscount ?? item.discount);
  ensureUnitPrices(item);
  return Number(item.unitDiscounts?.[index] ?? item.discount);
}

function setFieldRef(
  index: number,
  column: FieldColumn,
  element: Element | ComponentPublicInstance | null,
) {
  const key = `${index}:${column}`;
  if (element && "focus" in element && typeof element.focus === "function") {
    fieldRefs.set(key, element as { focus: () => void });
  } else {
    fieldRefs.delete(key);
  }
}

// Which of qty/discount/price are editable (and thus keyboard-navigable) on
// a given line, in on-screen left-to-right order.
function columnsForItem(item: LineItem): FieldColumn[] {
  const columns: FieldColumn[] = [];
  if (!readonly.value && !item.locked && item.qty >= 0) columns.push("qty");
  if (canEditDiscount(item)) {
    columns.push("discount");
  }
  if (canEditPrice(item)) {
    columns.push("price");
  }
  return columns;
}

function setDraftDiscount(item: LineItem, value: unknown) {
  const numeric = Number(value);
  item.discount = Number.isFinite(numeric) ? Math.min(100, Math.max(0, Math.trunc(numeric))) : 0;
  if (priceChangeMode.value === "discount") {
    // Price and discount are the same lever - the base price never moves,
    // only the discount taken off it does.
    item.price = Math.round((item.originalPrice ?? item.price) * 100) / 100;
  }
  if (item.qty > 0) {
    item.unitPrices = Array(Math.trunc(item.qty)).fill(item.price);
    item.unitDiscounts = Array(Math.trunc(item.qty)).fill(item.discount);
  }
  // A manual edit always wins over a discount-list default, so the star
  // (which means "this came from a list") no longer applies.
  item.discountListOverridden = false;
  if (priceChangeMode.value === "discount") item.priceListOverridden = false;
}

function setDraftPrice(item: LineItem, value: unknown) {
  const numeric = Number(value);
  const clamped = Number.isFinite(numeric) ? Math.min(999999.99, Math.max(0.01, numeric)) : 0.01;
  if (isUnknownItem(item)) {
    // No shelf price to discount from: the typed price is the price.
    item.price = Math.round(clamped * 100) / 100;
    item.originalPrice = item.price;
  } else if (priceChangeMode.value === "discount") {
    // The typed value is the price the cashier wants to charge; back it out
    // into a discount off the line's original price rather than replacing
    // the base price itself.
    const base = item.originalPrice && item.originalPrice > 0 ? item.originalPrice : item.price;
    const discount = base > 0 ? Math.min(100, Math.max(0, Math.round((1 - clamped / base) * 100))) : 0;
    item.price = Math.round(base * 100) / 100;
    item.discount = discount;
    item.discountListOverridden = false;
  } else {
    item.price = Math.round(clamped * 100) / 100;
  }
  if (item.qty > 0) {
    item.unitPrices = Array(Math.trunc(item.qty)).fill(item.price);
    item.unitDiscounts = Array(Math.trunc(item.qty)).fill(item.discount);
  }
  item.priceListOverridden = false;
}

function setUnitPrice(item: LineItem, index: number, value: unknown) {
  const numeric = Number(value);
  const clamped = Number.isFinite(numeric) ? Math.min(999999.99, Math.max(0.01, numeric)) : 0.01;
  ensureUnitPrices(item);
  if (priceChangeMode.value === "discount") {
    const base = item.originalPrice && item.originalPrice > 0 ? item.originalPrice : item.price;
    const discount = base > 0 ? Math.min(100, Math.max(0, Math.round((1 - clamped / base) * 100))) : 0;
    if (item.unitPrices) item.unitPrices[index] = Math.round(base * 100) / 100;
    if (item.unitDiscounts) item.unitDiscounts[index] = discount;
  } else {
    if (item.unitPrices) item.unitPrices[index] = Math.round(clamped * 100) / 100;
  }
}

function setUnitDiscount(item: LineItem, index: number, value: unknown) {
  const numeric = Number(value);
  const discount = Number.isFinite(numeric) ? Math.min(100, Math.max(0, Math.trunc(numeric))) : 0;
  ensureUnitPrices(item);
  if (item.unitDiscounts) item.unitDiscounts[index] = discount;
  if (priceChangeMode.value === "discount") {
    const base = item.originalPrice && item.originalPrice > 0 ? item.originalPrice : item.price;
    if (item.unitPrices) item.unitPrices[index] = Math.round(base * 100) / 100;
  }
}

function persistDiscount(item: LineItem): Promise<boolean> {
  if (isUnknownItem(item)) {
    // An unknown item's discount belongs to this sale alone: it is never
    // remembered for the product (and needs no custom-discount setting).
    item.discount = Math.min(100, Math.max(0, Math.trunc(Number(item.discount) || 0)));
    return Promise.resolve(true);
  }
  // Unless central says to remember them, a discount stays with this sale.
  if (!props.rememberDiscounts) return Promise.resolve(true);
  // Only a discount the cashier typed into the discount field is remembered
  // for the product. Central's live-cart discount, a discount turned off, or
  // one that came from editing the price belongs to this sale alone, and with
  // custom discounts off the backend would refuse it and block checkout.
  if (!discountEditable(item) || item.discountOff) return Promise.resolve(true);
  const pending = pendingDiscounts.get(item.code);
  if (pending) return pending;

  const discount = Math.min(100, Math.max(0, Math.trunc(Number(item.discount) || 0)));
  item.discount = discount;
  const previous = savedDiscounts.get(item.code) ?? discount;
  if (discount === previous) return Promise.resolve(true);

  const request = UpdateProductDiscount(item.code, discount)
    .then(() => {
      savedDiscounts.set(item.code, discount);
      emit("discount-saved", item.code, discount);
      return true;
    })
    .catch((error: unknown) => {
      item.discount = previous;
      if (item.qty > 0) item.unitDiscounts = Array(Math.trunc(item.qty)).fill(previous);
      emit(
        "discount-error",
        error instanceof Error ? error.message : String(error || t("Could not save discount.")),
      );
      return false;
    })
    .finally(() => pendingDiscounts.delete(item.code));
  pendingDiscounts.set(item.code, request);
  return request;
}

async function focusField(index: number, column: FieldColumn) {
  invoiceScroll.value?.children[index]?.scrollIntoView({ block: "nearest" });
  await nextTick();
  requestAnimationFrame(() => fieldRefs.get(`${index}:${column}`)?.focus());
}

function moveHorizontal(index: number, column: FieldColumn, direction: -1 | 1) {
  const item = displayItems.value[index];
  if (!item) return;
  const columns = columnsForItem(item);
  const targetIndex = columns.indexOf(column) + direction;
  const target = columns[targetIndex];
  if (target === undefined) return;
  focusField(index, target);
}

// Walks rows in `direction` until one has `column` editable - a locked or
// zero-qty line simply has no discount/price field to land on.
function moveVertical(index: number, column: FieldColumn, direction: -1 | 1) {
  let target = index + direction;
  while (target >= 0 && target < displayItems.value.length) {
    const item = displayItems.value[target];
    if (item && columnsForItem(item).includes(column)) {
      focusField(target, column);
      return;
    }
    target += direction;
  }
}

async function moveFromDiscount(item: LineItem, index: number, direction: -1 | 1) {
  await persistDiscount(item);
  moveVertical(index, "discount", direction);
}

async function moveFromDiscountH(item: LineItem, index: number, direction: -1 | 1) {
  await persistDiscount(item);
  moveHorizontal(index, "discount", direction);
}

// --- Item details dialog: keyboard mode for the per-unit discount/price grid.
// Same shape as the main list's navigation, but rows are unit indexes on the
// one open line rather than invoice lines.
type UnitColumn = "discount" | "price";
const unitFieldRefs = new Map<string, { focus: () => void }>();

function setUnitFieldRef(
  unitIndex: number,
  column: UnitColumn,
  element: Element | ComponentPublicInstance | null,
) {
  const key = `${unitIndex}:${column}`;
  if (element && "focus" in element && typeof element.focus === "function") {
    unitFieldRefs.set(key, element as { focus: () => void });
  } else {
    unitFieldRefs.delete(key);
  }
}

function unitColumns(): UnitColumn[] {
  const item = detailItem.value;
  if (!item) return [];
  const columns: UnitColumn[] = [];
  if (canEditUnitDiscount(item)) columns.push("discount");
  if (canEditUnitPrice(item)) columns.push("price");
  return columns;
}

function moveUnit(unitIndex: number, column: UnitColumn, direction: -1 | 1) {
  const item = detailItem.value;
  if (!item) return;
  const target = unitIndex + direction;
  if (target < 0 || target >= detailUnitCount(item)) return;
  requestAnimationFrame(() => unitFieldRefs.get(`${target}:${column}`)?.focus());
}

function moveUnitH(unitIndex: number, column: UnitColumn, direction: -1 | 1) {
  const columns = unitColumns();
  const target = columns[columns.indexOf(column) + direction];
  if (target === undefined) return;
  requestAnimationFrame(() => unitFieldRefs.get(`${unitIndex}:${target}`)?.focus());
}

async function flushChanges(): Promise<boolean> {
  const discountResults = await Promise.all(items.value.map(persistDiscount));
  return discountResults.every(Boolean);
}

const subtotal = computed(() => items.value.reduce((sum, i) => sum + itemGross(i), 0));
const totalDiscount = computed(() => items.value.reduce((sum, i) => sum + discountAmount(i), 0));
const subtotalCents = computed(() => items.value.reduce((sum, i) => sum + itemGrossCents(i), 0));
const discountedSubtotalCents = computed(() =>
  items.value.reduce((sum, i) => sum + discountedItemCents(i), 0),
);

function remoteTitle(item: LineItem): string {
  return item.remote ? liveOverrideTitle(item.remote) : "";
}

// Puts central's live-cart overrides on the lines they name and takes them off
// the rest, giving a freed line back its own price and discount. The till
// prices from central's values whatever these say; this is so the cart shows
// them. Returns whether any line changed.
// Whether central's mark on a line is unchanged, field by field: a line back
// from hold has been through the backend's JSON, which reorders its keys.
function sameRemote(a: RemoteLine, b: RemoteLine | undefined): boolean {
  return (
    !!b &&
    (a.priceCents ?? null) === (b.priceCents ?? null) &&
    (a.discount ?? null) === (b.discount ?? null) &&
    Boolean(a.noDeal) === Boolean(b.noDeal) &&
    (a.unknownDeal || undefined) === (b.unknownDeal || undefined) &&
    a.prevPrice === b.prevPrice &&
    a.prevDiscount === b.prevDiscount
  );
}

function applyRemoteOverrides(lines: LiveCartLineOverride[]): boolean {
  let changed = false;
  for (const item of items.value) {
    const o = liveOverrideFor(item, lines, isUnknownItem(item));
    const qty = Math.max(1, Math.trunc(item.qty));
    if (!o) {
      if (!item.remote) continue;
      item.price = item.remote.prevPrice;
      item.discount = item.remote.prevDiscount;
      item.unitPrices = Array(qty).fill(item.price);
      item.unitDiscounts = Array(qty).fill(item.discount);
      delete item.remote;
      changed = true;
      continue;
    }
    const prevPrice = item.remote?.prevPrice ?? Number(item.price);
    const prevDiscount = item.remote?.prevDiscount ?? Number(item.discount);
    const next: RemoteLine = {
      priceCents: o.price_cents ?? null,
      discount: o.discount ?? null,
      noDeal: Boolean(o.no_deal),
      unknownDeal: o.unknown_deal || undefined,
      prevPrice,
      prevDiscount,
    };
    if (sameRemote(next, item.remote)) continue;
    item.remote = next;
    item.price = o.price_cents != null ? o.price_cents / 100 : Number(item.originalPrice ?? prevPrice);
    item.discount = o.discount != null ? o.discount : Number(item.originalDiscount ?? prevDiscount);
    item.discountOff = false;
    item.dealOff = false;
    item.unitPrices = Array(qty).fill(item.price);
    item.unitDiscounts = Array(qty).fill(item.discount);
    changed = true;
  }
  return changed;
}

defineExpose({
  applyRemoteOverrides,
  subtotal,
  totalDiscount,
  subtotalCents,
  discountedSubtotalCents,
  addItem,
  applyListPricing,
  addExchangeItems,
  items,
  clearItems,
  flushChanges,
});
</script>

<style scoped>
.invoice-item-unknown {
  background: rgba(var(--k-theme-warning), 0.18);
}

.invoice-item-actions {
  align-self: stretch;
  align-items: stretch !important;
  justify-content: flex-end;
  margin-inline-start: auto;
  white-space: nowrap;
}

.invoice-item-variant {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  vertical-align: middle;
}
.invoice-item-color {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.invoice-item-size {
  padding: 0 8px;
  border: 1px solid rgba(var(--k-theme-on-surface), 0.3);
  border-radius: 999px;
  color: rgba(var(--k-theme-on-surface), 0.75);
  font-size: 0.6875rem;
  font-weight: 600;
  line-height: 17px;
}

.invoice-items-header {
  position: sticky;
  top: 0;
  z-index: 2;
  display: flex;
  /* The lines' own padding: 24px at the start, 16px at the end. */
  align-items: stretch;
  /* No vertical padding: the cells fill the header's height (and carry their
     own), so the column lines run its full height and on into the rows. */
  padding: 0 16px 0 24px;
  min-height: 34px;
  background: var(--kashi-app-background, #f7f7f7);
  border-bottom: 1px solid var(--cart-line);
  font-size: 0.6875rem;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: rgba(var(--k-theme-on-surface), 0.55);
  white-space: nowrap;
}
.invoice-items-header__item {
  display: flex;
  flex: 1 1 auto;
  align-items: center;
  padding-block: 8px;
}
.invoice-items-header__col {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
  box-sizing: border-box;
  text-align: center;
}
/* The same widths as the controls under them. */
.invoice-header-qty {
  width: 46px;
}
.invoice-header-discount {
  width: 44px;
}
.invoice-header-price {
  width: 64px;
}
.invoice-items--discount-chips .invoice-header-price {
  width: 100px;
}
.invoice-header-delete {
  flex: 0 0 36px;
  width: 36px;
}

.invoice-qty-control,
.invoice-discount-control,
.invoice-delete-control {
  display: flex;
  flex: 0 0 auto;
  justify-content: center;
}

.invoice-qty-control {
  box-sizing: border-box;
  align-items: stretch;
  width: 46px;
}

/* The pad reserves room for 999; the cart's highlight should hug the number. */
.invoice-qty-control :deep(.number-pad-activator) {
  min-width: 0 !important;
  padding-inline: 6px;
}
/* The number's button fills its whole cell, so its hover and focus highlight
   does too (square, edge to edge, the number centred). */
.invoice-qty-control :deep(.number-pad-activator),
.invoice-discount-control :deep(.number-pad-activator) {
  align-items: center;
  align-self: stretch;
  border-radius: 0;
  flex: 1 1 auto;
}

.invoice-discount-control {
  box-sizing: border-box;
  align-items: stretch;
  width: 44px;
}

.invoice-delete-control {
  /* The row's cells stretch to its full height, so say where the button sits in
     its: in the middle, level with the numbers beside it. */
  align-items: center;
  width: 36px;
}

.invoice-items :deep(.k-list-item__content) {
  min-width: 0;
}

.invoice-items :deep(.k-list-item__append) {
  justify-content: flex-end;
  margin-inline-start: auto;
  /* The whole row's height, so the column dividers run top to bottom. */
  align-self: stretch;
}

.invoice-items :deep(.k-list-item) {
  /* The row has no padding at the start or top and bottom: the item cell's
     own tap/hover area (the trigger below) carries it, so its highlight fills
     the whole cell, edge to edge. */
  padding: 0 16px 0 0;
}
.invoice-items :deep(.k-list-item__content) {
  align-self: stretch;
  display: flex;
  flex-direction: column;
}
.invoice-items :deep(.k-list-item-title) {
  display: flex;
  flex: 1 1 auto;
}

.invoice-items {
  /* The one line under the header. */
  --cart-line: rgba(var(--k-border-color), 0.22);
  height: 100%;
  overflow-y: auto;
}
/* Only the header has a line under it; the rows run together. */

.invoice-item-details-trigger {
  background: transparent;
  border: 0;
  border-radius: 0;
  color: inherit;
  cursor: pointer;
  display: flex;
  align-items: center;
  flex: 1 1 auto;
  align-self: stretch;
  margin: 0;
  min-height: 48px;
  min-width: 0;
  overflow: hidden;
  padding: 4px 6px 4px 24px;
  text-align: start;
}

/* The name opens the details and a chip does its own thing: side by side, never
   one inside the other. */
.invoice-item-title-row {
  align-items: stretch;
  display: flex;
  flex: 1 1 auto;
  gap: 10px;
  max-width: 100%;
}
/* Chips beside the name stay centred; only the trigger fills the cell. */
.invoice-item-title-row > :not(.invoice-item-details-trigger) {
  align-self: center;
}

.invoice-item-name-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  max-width: 100%;
}
.invoice-item-seller {
  flex: 0 0 auto;
}

.invoice-item-name,
.invoice-item-code {
  display: block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* Why a returned line's credit isn't its shelf price, in colour. */
.invoice-exchange-tone--charged {
  color: rgb(var(--k-theme-warning)) !important;
  font-weight: 600;
}
.invoice-exchange-tone--free {
  color: rgb(var(--k-theme-success)) !important;
  font-weight: 600;
}

.invoice-item-exchange-note {
  display: block;
  color: rgba(var(--k-theme-on-surface), 0.7);
  line-height: 1.3;
  white-space: normal;
}

/* Name over code, with the sale option chip beside the pair and centred on
   it; the pair takes the row's spare room, so the chips line up down the
   cart, and a long name still ellipsizes instead of pushing the chip away. */
.invoice-price-values {
  min-width: 48px;
}

.invoice-price-discount {
  display: flex;
  justify-content: flex-start;
  width: 46px;
}

.invoice-item-title-text {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  align-items: flex-start;
  min-width: 0;
  max-width: 100%;
}

.invoice-deal-chip-text {
  display: flex;
  flex-direction: column;
  line-height: 1.15;
}

.invoice-deal-chip-sub {
  font-size: 0.65rem;
  opacity: 0.85;
}

.unknown-deal-choices {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.unknown-deal-choice {
  height: auto !important;
  min-height: 56px;
  justify-content: flex-start;
  text-align: start;
}

.unknown-deal-choice-text {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  white-space: normal;
  text-transform: none;
}

.invoice-item-sale-option.k-chip--size-x-small:has(.invoice-deal-chip-text) {
  height: auto;
  padding-block: 2px;
}

.invoice-item-sale-option {
  flex-shrink: 0;
}

.invoice-item-details-trigger:hover,
.invoice-item-details-trigger:focus-visible {
  background: rgba(var(--k-theme-primary), 0.1);
}

.invoice-item-details-trigger:focus-visible {
  outline: 2px solid rgba(var(--k-theme-primary), 0.45);
  outline-offset: 1px;
}

.invoice-unit-lines {
  background: rgba(var(--k-theme-on-surface), 0.035);
  border-inline-start: 2px solid rgba(var(--k-theme-primary), 0.3);
  max-height: 280px;
  overflow-y: auto;
  padding: 6px 12px;
}

.invoice-unit-line {
  min-height: 44px;
  padding: 0 12px;
  border-radius: 8px;
  background: rgba(var(--k-theme-on-surface), 0.04);
}
.invoice-unit-lines {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.line-note {
  margin-bottom: 12px;
  padding: 8px 12px 10px;
  border: 1px solid transparent;
  border-radius: 10px;
  background: rgba(var(--k-theme-on-surface), 0.05);
  transition: border-color 120ms ease, background-color 120ms ease;
}
.line-note--focused {
  border-color: rgb(var(--k-theme-primary));
  background: rgba(var(--k-theme-primary), 0.05);
}
.line-note-head {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 4px;
  color: rgba(var(--k-theme-on-surface), 0.6);
}
.line-note-title {
  font-size: 0.75rem;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}
.line-note-count {
  font-size: 0.75rem;
  font-variant-numeric: tabular-nums;
}
.line-note-input {
  display: block;
  width: 100%;
  min-height: 64px;
  padding: 0;
  background: transparent;
  border: 0;
  outline: 0;
  color: inherit;
  font: inherit;
  line-height: 1.4;
  resize: none;
}
.line-note-input::placeholder {
  color: rgba(var(--k-theme-on-surface), 0.4);
}
/* Floats over the bottom of the screen as a card; the dialog behind it
   doesn't move. Side padding leaves room for the close button. */
.line-note-keyboard {
  position: fixed;
  right: 16px;
  bottom: 16px;
  left: 16px;
  box-sizing: border-box;
  max-width: 1120px;
  margin: 0 auto;
  /* Room at both sides for the Close button at the bottom right, so the keys
     stay centred. */
  padding: 12px 132px;
  background: rgb(var(--k-theme-surface));
  /* It is teleported out of the app root, which is what sets the text colour,
     so say it here: otherwise the keys' labels stay black in the dark theme. */
  color: rgb(var(--k-theme-on-surface));
  border: 1px solid rgba(var(--k-border-color), 0.16);
  border-radius: 16px;
  box-shadow: 0 12px 40px rgba(0, 0, 0, 0.32);
}
.line-note-keyboard > .inline-keyboard {
  max-width: 1000px;
  margin: 0 auto;
}
.line-note-keyboard-close {
  position: absolute;
  right: 16px;
  bottom: 16px;
  height: 48px;
  z-index: 1;
}
.invoice-units-title {
  margin: 4px 0 8px;
  font-size: 0.75rem;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: rgba(var(--k-theme-on-surface), 0.6);
}

/* "Sold by" in the item details: a plain dropdown. */
.line-salesperson {
  margin-bottom: 16px;
}

.invoice-item-details-content {
  overflow-y: auto;
}

.invoice-price-editor {
  background: transparent;
  border: 0;
  border-radius: 6px;
  color: inherit;
  cursor: pointer;
  flex: 1 1 auto;
  min-height: 36px;
  padding: 2px 5px;
}

/* One width for every line, with its prices centred in it, so each line's
   final price falls on the same vertical line whether or not a discount
   sits beside the list price. */
.invoice-price-control {
  box-sizing: border-box;
  flex: 0 0 64px;
  justify-content: center;
  width: 64px;
}
.invoice-price-editor.invoice-price-control {
  border-radius: 0;
}

/* Room for the discount chip slot beside the prices, while any line has one. */
.invoice-items--discount-chips .invoice-price-control {
  flex-basis: 100px;
  width: 100px;
}

.invoice-price-value {
  align-items: center;
  display: flex;
  gap: 4px;
  justify-content: center;
}

.invoice-price-values {
  align-items: center;
  display: flex;
  flex-direction: column;
}

.invoice-price-editor:hover,
.invoice-price-editor:focus-visible {
  background: rgba(var(--k-theme-primary), 0.09);
  outline: none;
}

.invoice-price-editor--keyboard:focus {
  background: rgba(var(--k-theme-primary), 0.14);
  outline: 2px solid rgba(var(--k-theme-primary), 0.5);
  outline-offset: 1px;
}
</style>
