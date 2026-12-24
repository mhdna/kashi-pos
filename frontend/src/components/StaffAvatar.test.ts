// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import ui from "@/ui";
import people from "@/lib/testdata/salespersons_with_view_photo.json";
import { clearViewPhotos } from "@/lib/viewPhotos";

const GetSalespersonViewPhoto = vi.fn(async (id: number) => `data:image/jpeg;base64,${id}`);
vi.mock("../../wailsjs/go/main/App", () => ({ GetSalespersonViewPhoto: (id: number) => GetSalespersonViewPhoto(id) }));

import StaffAvatar from "./StaffAvatar.vue";

let wrapper: VueWrapper<any> | null = null;
afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  clearViewPhotos();
  GetSalespersonViewPhoto.mockClear();
});

async function show(props: { salespersonId: number; viewPhotoSha?: string }) {
  wrapper = mount(StaffAvatar, { props: { name: "Lama D.", color: "#C2185B", size: 48, ...props }, global: { plugins: [ui] } });
  await flushPromises();
  return wrapper;
}

describe("StaffAvatar", () => {
  // The person exactly as ListSalespersons returns them (written by
  // TestListSalespersons_CarriesViewPhotoSha).
  it("shows the viewing picture of a person the till says has one, in black and white, at the same size", async () => {
    const lama = (people as any[])[0];
    expect(lama.viewPhotoSha).toBe("v1");
    const w = await show({ salespersonId: lama.id, viewPhotoSha: lama.viewPhotoSha });
    expect(GetSalespersonViewPhoto).toHaveBeenCalledWith(lama.id);
    const img = w.find('[data-test="staff-photo"] img');
    expect(img.attributes("src")).toBe(`data:image/jpeg;base64,${lama.id}`);
    expect(img.classes()).toContain("staff-avatar__img");
    expect(w.find('[data-test="staff-photo"]').attributes("style")).toContain("48px");
    expect(w.find('[data-test="staff-initials"]').exists()).toBe(false);
  });

  it("shows initials without a picture, without asking", async () => {
    const w = await show({ salespersonId: 3, viewPhotoSha: "" });
    expect(GetSalespersonViewPhoto).not.toHaveBeenCalled();
    expect(w.find('[data-test="staff-initials"]').text()).toBe("LD");
    expect(w.find('[data-test="staff-photo"]').exists()).toBe(false);
  });

  it("falls back to initials when the picture can't be had", async () => {
    GetSalespersonViewPhoto.mockResolvedValueOnce("");
    const w = await show({ salespersonId: 3, viewPhotoSha: "v1" });
    expect(w.find('[data-test="staff-initials"]').exists()).toBe(true);
  });

  it("swaps to the new picture when it changes, and back to initials when removed", async () => {
    const w = await show({ salespersonId: 3, viewPhotoSha: "v1" });
    GetSalespersonViewPhoto.mockResolvedValueOnce("data:image/jpeg;base64,new");
    await w.setProps({ viewPhotoSha: "v2" });
    await flushPromises();
    expect(w.find('[data-test="staff-photo"] img').attributes("src")).toBe("data:image/jpeg;base64,new");
    await w.setProps({ viewPhotoSha: "" });
    await flushPromises();
    expect(w.find('[data-test="staff-initials"]').exists()).toBe(true);
  });

  it("rings the picture in the person's own colour", async () => {
    const w = await show({ salespersonId: 5, viewPhotoSha: "abc" });
    expect(w.find("[data-test=staff-photo]").attributes("style")).toContain("border-color: #C2185B");
  });
});
