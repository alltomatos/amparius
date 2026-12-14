import { h } from "preact";
import TitlePanel from "./PayablePanel.js";

export default function ReceivablePanel(props) {
  return h(TitlePanel, { ...props, direction: "receivable" });
}
