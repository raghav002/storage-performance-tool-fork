import React from "react";
import ReactDOM from "react-dom/client";
import { MantineProvider } from "@mantine/core";
import App from "./App";
import { theme } from "./theme";
import { designVariables, palette } from "./design";
import "./styles.css";
ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <MantineProvider
      theme={theme}
      forceColorScheme="light"
      cssVariablesResolver={() => ({
        variables: designVariables,
        light: {
          "--mantine-color-body": palette.canvas,
          "--mantine-color-text": palette.text,
        },
        dark: {},
      })}
    >
      <App />
    </MantineProvider>
  </React.StrictMode>,
);
