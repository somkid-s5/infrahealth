(function () {
  "use strict";

  const binding = window.go && window.go.main && window.go.main.InfraHealth;
  if (!binding) {
    console.error("Infrastructure Health Wails binding is unavailable");
    return;
  }

  const call = (method, ...args) => {
    if (typeof binding[method] !== "function") {
      return Promise.reject(new Error(`Wails method ${method} is unavailable`));
    }
    return binding[method](...args);
  };

  window.infraHealth = {
    getDashboard: () => call("GetDashboard"),
    listTargets: () => call("ListTargets"),
    listCredentialProfiles: () => call("ListCredentialProfiles"),
    listHistory: () => call("ListHistory"),
    listResultDetails: (refs) => call("ListResultDetails", refs),
    listIssues: () => call("ListIssues"),
    listActivity: () => call("ListActivity"),
    observeTargetSSHFingerprint: (targetID) => call("ObserveTargetSSHFingerprint", targetID),
    confirmTargetSSHFingerprint: (targetID, fingerprint) => call("ConfirmTargetSSHFingerprint", targetID, fingerprint),
    saveTarget: (input) => call("SaveTarget", input),
    deleteTarget: (targetID) => call("DeleteTarget", targetID),
    saveCredentialProfile: (input) => call("SaveCredentialProfile", input),
    deleteCredentialProfile: (profileID) => call("DeleteCredentialProfile", profileID),
    testConnection: (targetID) => call("TestConnection", targetID),
    startRun: (plan, onProgress) => {
      let stopListening;
      if (typeof onProgress === "function" && window.runtime && window.runtime.EventsOn) {
        stopListening = window.runtime.EventsOn("infrahealth:progress", onProgress);
      }
      return Promise.resolve(call("StartRun", plan)).finally(() => stopListening && stopListening());
    },
    cancelRun: (runID) => call("CancelRun", runID || ""),
    exportRun: (runID, format) => call("ExportRun", runID, format),
    saveRunExport: (runID, format) => call("SaveRunExport", runID, format),
    saveConfigurationExport: (password) => call("SaveConfigurationExport", password),
    importConfiguration: (content, password) => call("ImportConfiguration", content, password),
    openConfiguration: () => undefined,
  };
})();
