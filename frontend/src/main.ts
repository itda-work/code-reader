import { mount } from "svelte";
import "./app.css";
import App from "./App.svelte";
import { stayHere } from "./lib/stay";

stayHere(window);

mount(App, { target: document.getElementById("app")! });
