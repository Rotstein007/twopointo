import { useEffect, useRef } from "react";
import QRCode from "qrcode";

interface Props {
  value: string;
  /** Canvas edge size in px (default 256). */
  size?: number;
}

/**
 * Renders a QR code for `value` onto a <canvas> element.
 * Uses the `qrcode` npm package — pure-JS, no network call.
 */
export default function QRCodeCanvas({ value, size = 256 }: Props) {
  const ref = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    if (!ref.current || !value) return;
    QRCode.toCanvas(ref.current, value, {
      width: size,
      margin: 1,
      color: { dark: "#000000", light: "#ffffff" },
    }).catch(() => {});
  }, [value, size]);

  return (
    <canvas
      ref={ref}
      style={{ display: "block", margin: "12px auto", borderRadius: "4px" }}
    />
  );
}
