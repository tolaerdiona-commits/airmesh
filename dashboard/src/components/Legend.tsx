import { AQI_BAND } from "../labels";
import { AQI_BANDS } from "../types";

export function Legend() {
  return (
    <ul className="legend" aria-label="Air quality colors">
      {AQI_BANDS.map((b) => (
        <li key={b}>
          <span className="swatch" style={{ background: AQI_BAND[b].color }} aria-hidden="true" />
          {AQI_BAND[b].label}
        </li>
      ))}
    </ul>
  );
}
