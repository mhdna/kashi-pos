<script setup lang="ts">
// A product that asks what it is being sold as: a season, or the stand it came
// from. Each choice says what the line gets as it, a percent or a deal ("$10",
// "B1G2"), so the cashier can check it against the sign on the stand.
import { computed } from "vue";
import { saleOptionGives, saleOptionLook, type SaleOption } from "@/lib/saleOptions";
import { t } from "@/i18n";

const props = defineProps<{ modelValue: boolean; product: any }>();
const emit = defineEmits<{ "update:modelValue": [value: boolean]; select: [option: SaleOption] }>();

const options = computed<SaleOption[]>(() => props.product?.saleOptions ?? []);
const details = computed(() =>
  [props.product?.code, props.product?.color, props.product?.size].filter(Boolean).join(", "),
);
</script>

<template>
  <k-dialog :model-value="modelValue" max-width="420" @update:model-value="emit('update:modelValue', $event)">
    <k-card v-if="product">
      <k-card-title class="text-h5 pb-0">{{ product.name }}</k-card-title>
      <k-card-subtitle class="text-subtitle-1" data-test="sale-option-details">{{ details }}</k-card-subtitle>
      <k-card-text class="sale-option-grid pt-3 pb-1">
        <k-btn
          v-for="(option, index) in options"
          :key="option.name"
          :autofocus="index === 0"
          class="sale-option-tile"
          :color="saleOptionLook(option.name).color"
          height="124"
          variant="flat"
          @click="emit('select', option)"
        >
          <div class="d-flex flex-column align-center ga-1">
            <k-icon :icon="saleOptionLook(option.name).icon" size="32" />
            <span class="sale-option-name">{{ t(option.name) }}</span>
            <span v-if="saleOptionGives(option)" class="sale-option-gives">{{ saleOptionGives(option) }}</span>
          </div>
        </k-btn>
      </k-card-text>
      <k-card-actions>
        <k-spacer />
        <k-btn size="large" :text="t('Cancel')" @click="emit('update:modelValue', false)" />
      </k-card-actions>
    </k-card>
  </k-dialog>
</template>

<style scoped>
.sale-option-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.sale-option-tile {
  text-transform: none;
  letter-spacing: normal;
  white-space: normal;
  border-radius: 12px;
}

.sale-option-name {
  font-size: 1.25rem;
  font-weight: 800;
  line-height: 1.1;
  overflow-wrap: anywhere;
}

.sale-option-gives {
  font-size: 1.1rem;
  font-weight: 700;
}
</style>
