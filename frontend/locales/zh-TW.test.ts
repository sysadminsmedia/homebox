import { IntlMessageFormat } from "intl-messageformat";
import { expect, test } from "vitest";

import messages from "./zh-TW.json";

test.each(Object.entries(messages.reports.label_generator))(
  "label generator message %s is valid ICU",
  (_key, message) => {
    expect(() => new IntlMessageFormat(message, "zh-TW")).not.toThrow();
  }
);
