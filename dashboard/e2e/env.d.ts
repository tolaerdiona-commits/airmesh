// The browser tests run under Node but only read environment variables, so a
// minimal declaration stands in for @types/node.
declare const process: { env: Record<string, string | undefined> };
