import { expect, test } from "bun:test"
import { parseCsv } from "../src/server/csv"

test("parses quoted cells, escaped quotes and CRLF", () => {
  expect(parseCsv('a,b\r\n"x, y","say ""hi"""\r\n')).toEqual([{ a: "x, y", b: 'say "hi"' }])
})
