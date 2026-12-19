import { faker } from "@faker-js/faker";
import { describe, expect, test } from "vitest";
import { factories } from "../factories";

describe("external codes", () => {
  test("the setting is off by default and survives updates from clients that don't send it", async () => {
    const { client } = await factories.client.singleUse();
    const { data: user } = await client.user.self();
    const gid = user.item.defaultGroupId;

    const { data: initial } = await client.group.get(gid);
    expect(initial.externalCodesEnabled).toBe(false);

    const { response, data: enabled } = await client.group.update(
      { name: initial.name, currency: "eur", externalCodesEnabled: true },
      gid
    );
    expect(response.status).toBe(200);
    expect(enabled.externalCodesEnabled).toBe(true);

    // An update without the field keeps the setting.
    const { data: renamed } = await client.group.update({ name: faker.person.firstName(), currency: "eur" }, gid);
    expect(renamed.externalCodesEnabled).toBe(true);
  });

  test("an item can be found by its external code, including codes that are URLs", async () => {
    const { client } = await factories.client.singleUse();
    const { data: types } = await client.entityTypes.getAll();
    const itemType = types.find(t => !t.isLocation)!;
    const locationType = types.find(t => t.isLocation)!;

    const { data: location } = await client.items.createLocation({
      name: "Shelf",
      description: "",
      parentId: null,
      entityTypeId: locationType.id,
      quantity: 1,
      tagIds: [],
      externalCode: "SHELF-01",
    });
    expect(location.externalCode).toBe("SHELF-01");

    const code = `https://assets.example.com/tag/${faker.string.alphanumeric(8)}?src=qr#x`;
    const { response, data: item } = await client.items.create({
      name: "Drill",
      description: "",
      quantity: 1,
      parentId: location.id,
      entityTypeId: itemType.id,
      tagIds: [],
      // A trailing newline is what many handheld scanners append.
      externalCode: `${code}\n`,
    });
    expect(response.status).toBe(201);
    expect(item.externalCode).toBe(code);

    const found = await client.items.lookupByExternalCode(code);
    expect(found.response.status).toBe(200);
    expect(found.data.id).toBe(item.id);

    const foundLocation = await client.items.lookupByExternalCode("SHELF-01");
    expect(foundLocation.data.id).toBe(location.id);

    const missing = await client.items.lookupByExternalCode("does-not-exist");
    expect(missing.response.status).toBe(404);
  });

  test("the 255-byte limit applies to the code without a scanner's CR/LF", async () => {
    const { client } = await factories.client.singleUse();
    const { data: types } = await client.entityTypes.getAll();
    const locationType = types.find(t => t.isLocation)!;
    const create = (externalCode: string) =>
      client.items.createLocation({
        name: faker.string.alphanumeric(8),
        description: "",
        parentId: null,
        entityTypeId: locationType.id,
        quantity: 1,
        tagIds: [],
        externalCode,
      });

    const code = faker.string.alphanumeric(255);
    const ok = await create(`${code}\r\n`);
    expect(ok.response.status).toBe(201);
    expect(ok.data.externalCode).toBe(code);

    const tooLong = await create(faker.string.alphanumeric(256));
    expect(tooLong.response.status).toBe(422);
  });

  test("creating from a template applies the same limit after removing CR/LF", async () => {
    const { client } = await factories.client.singleUse();
    const { data: types } = await client.entityTypes.getAll();
    const itemType = types.find(t => !t.isLocation)!;
    const { data: location } = await client.items.createLocation(factories.location());
    const { data: template } = await client.templates.create(factories.template());
    const createItem = (externalCode: string) =>
      client.templates.createItem(template.id, {
        name: faker.string.alphanumeric(8),
        description: "",
        parentId: location.id,
        entityTypeId: itemType.id,
        quantity: 1,
        tagIds: [],
        externalCode,
      });

    const code = faker.string.alphanumeric(255);
    const ok = await createItem(`${code}\r\n`);
    expect(ok.response.status).toBe(201);
    expect(ok.data.externalCode).toBe(code);

    const tooLong = await createItem(faker.string.alphanumeric(256));
    expect(tooLong.response.status).toBe(422);
  });

  test("Homebox's own label links are rejected as external codes", async () => {
    const { client } = await factories.client.singleUse();
    const { data: types } = await client.entityTypes.getAll();
    const locationType = types.find(t => t.isLocation)!;

    const create = (externalCode: string) =>
      client.items.createLocation({
        name: faker.word.noun(),
        description: "",
        parentId: null,
        entityTypeId: locationType.id,
        quantity: 1,
        tagIds: [],
        externalCode,
      });

    for (const code of [
      `https://hb.example/homebox/item/${faker.string.uuid()}`,
      `hb.example/location/${faker.string.uuid()}/edit`,
      "https://hb.example/a/000001",
    ]) {
      const { response } = await create(code);
      expect(response.status, code).toBe(422);
    }

    // Links that only look similar stay usable.
    const { response } = await create("https://shop.example/items");
    expect(response.status).toBe(201);
  });

  test("a code is unique within a collection", async () => {
    const { client } = await factories.client.singleUse();
    const { data: types } = await client.entityTypes.getAll();
    const locationType = types.find(t => t.isLocation)!;

    const create = (externalCode: string) =>
      client.items.createLocation({
        name: faker.word.noun(),
        description: "",
        parentId: null,
        entityTypeId: locationType.id,
        quantity: 1,
        tagIds: [],
        externalCode,
      });

    const first = await create("TAG-1");
    expect(first.response.status).toBe(201);

    const second = await create("TAG-1");
    expect(second.response.status).toBe(409);

    // Patching another entity onto the same code is rejected too.
    const other = await create("");
    expect(other.response.status).toBe(201);
    const patch = await client.items.patch(other.data.id, { id: other.data.id, externalCode: "TAG-1" });
    expect(patch.response.status).toBe(409);

    // The same code is fine in another user's collection.
    const { client: otherClient } = await factories.client.singleUse();
    const { data: otherTypes } = await otherClient.entityTypes.getAll();
    const otherLoc = await otherClient.items.createLocation({
      name: "Elsewhere",
      description: "",
      parentId: null,
      entityTypeId: otherTypes.find(t => t.isLocation)!.id,
      quantity: 1,
      tagIds: [],
      externalCode: "TAG-1",
    });
    expect(otherLoc.response.status).toBe(201);
  });

  test("CSV import: invalid codes are a 422 field error and nothing is imported", async () => {
    const { client } = await factories.client.singleUse();
    for (const code of ["https://hb.example/a/000-001", "ä".repeat(200)]) {
      const name = faker.string.alphanumeric(12);
      const sheet = `HB.location\tHB.name\tHB.external_code\nShelf\t${name}\t${code}\n`;
      const { response } = await client.items.import(new Blob([sheet], { type: "text/csv" }));
      expect(response.status, code.slice(0, 30)).toBe(422);
      const { data } = await client.items.getAll({ q: name });
      expect(data.items).toHaveLength(0);
    }
  });
});
