<!--
  A staff member's avatar on the Attendance page: their viewing picture from
  kashi in black and white, centered, or their initials when they have none
  (or it can't be loaded). Same size either way.
-->
<template>
  <k-avatar
    v-if="url"
    :size="size"
    class="staff-avatar"
    :class="{ 'staff-avatar--no-border': noBorder }"
    :style="{ borderColor: color || '#000' }"
    data-test="staff-photo"
  >
    <img :src="url" :alt="name" class="staff-avatar__img" :class="{ 'staff-avatar__img--colored': colored }" />
  </k-avatar>
  <InitialsAvatar v-else :name="name || '?'" :color="color" :size="size" data-test="staff-initials" />
</template>

<script setup lang="ts">
import { ref, watch } from "vue";
import InitialsAvatar from "@/components/InitialsAvatar.vue";
import { viewPhotoUrl } from "@/lib/viewPhotos";
import { GetSalespersonViewPhoto } from "../../wailsjs/go/main/App";

const props = withDefaults(
  defineProps<{ salespersonId: number; viewPhotoSha?: string; name: string; color?: string; size?: number; colored?: boolean; noBorder?: boolean }>(),
  { viewPhotoSha: "", color: undefined, size: 48, colored: false, noBorder: false },
);

const url = ref("");

watch(
  () => `${props.salespersonId}|${props.viewPhotoSha || ""}`,
  async (key) => {
    if (!props.viewPhotoSha) {
      url.value = "";
      return;
    }
    const got = await viewPhotoUrl(props.salespersonId, props.viewPhotoSha, GetSalespersonViewPhoto);
    // Still the same person and picture once it arrives.
    if (key === `${props.salespersonId}|${props.viewPhotoSha || ""}`) url.value = got;
  },
  { immediate: true },
);
</script>

<style scoped>
.staff-avatar {
  overflow: hidden;
  box-sizing: border-box;
  border: 3px solid;
}
.staff-avatar__img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: center;
  filter: grayscale(1) contrast(1.45);
  transition: filter 0.2s ease;
  display: block;
}
/* In the salesperson picker, once someone is picked the others lose their ring. */
.staff-avatar--no-border {
  border-width: 0;
}
/* The selected person (salesperson picker) shows in colour. */
.staff-avatar__img--colored {
  filter: none;
}
</style>
