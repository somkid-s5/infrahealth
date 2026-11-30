import App from "./App.svelte";
import "./shell.css";
import { mount } from "svelte";

const isBrowserWithoutBackend =
  typeof window !== "undefined" &&
  !(window as unknown as { infraHealth?: unknown }).infraHealth &&
  !window.location.search.includes("empty");

const uiMode =
  import.meta.env.VITE_UI_MODE === "mock" || isBrowserWithoutBackend
    ? "mock"
    : "production";
document.documentElement.dataset.uiMode = uiMode;

const target = document.getElementById("app");
if (!target) throw new Error("Infra Health shell mount target is missing");

const app = mount(App, { target });

export default app;
