// Pure functions: nothing here reads the page or calls Chrome.

// language is the one of the two the extension has.
export function language(ui) {
  return /^ja\b/i.test(ui) ? "ja" : "en";
}

// connection says how the extension stands with asagao, by its answer to hello or by the
// error in its place: the message to show, and whether the extension is to be loaded again.
export function connection({ hello, error, build }) {
  if (error) {
    switch (error.code) {
      case "protocol":
        // (the host knows a newer version of the messages, or only an older one)
        return error.supported > error.known
          ? { state: "old_extension", message: "oldExtension", reload: true }
          : { state: "old_asagao", message: "oldAsagao" };
      case "new_store":
        return { state: "old_asagao", message: "oldAsagao" };
      case "no_store":
        return { state: "no_store", message: "noStore" };
      case "old_store":
        return { state: "old_store", message: "oldStore" };
      case "bad_config":
        return { state: "bad_config", message: "badConfig" };
      case "unreachable":
        return { state: "unreachable", message: "unreachable" };
      default:
        return { state: "failed", message: "failed" };
    }
  }
  if (build !== "dev" && typeof hello?.extension === "string" && hello.extension !== build) {
    return { state: "connected", message: "newerFiles", reload: true };
  }
  return { state: "connected", message: "connected" };
}
