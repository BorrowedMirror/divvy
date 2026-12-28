import { useTranslation } from "react-i18next";

import { cx } from "@lib/cx";
import { activeLocale, formatAmount } from "@lib/format";
import { PILL, RARITY_CLASS } from "@lib/itemStyle";
import { compareListing } from "@lib/listingMods";
import type { ListingItem_Serialize, ListingMod_Serialize, StatFilter_Serialize } from "@src/bindings";

/** The item behind a listing; with `stats`, also how it differs from the item being priced. */
export function ListingCard({
  item,
  itemLevel,
  stats,
}: {
  item: ListingItem_Serialize;
  itemLevel: number | null;
  stats: readonly StatFilter_Serialize[] | null;
}) {
  const { t } = useTranslation();
  const { rows, missing } = compareListing(item.mods, stats ?? []);
  return (
    <div className="flex flex-col gap-2" data-testid="listing-card">
      <div>
        <p className={cx("text-base leading-tight font-semibold", RARITY_CLASS[item.rarity])}>
          {item.name ?? item.base_type}
        </p>
        {item.name && <p className="text-xs text-muted">{item.base_type}</p>}
      </div>
      <div className="flex flex-wrap gap-1 text-xs text-muted">
        {itemLevel !== null && <span className={cx(PILL, "bg-surface-2")}>{t("item.ilvl", { value: itemLevel })}</span>}
        {item.properties.map((p) => (
          <span key={p.name} className={cx(PILL, "bg-surface-2")}>
            {p.name} {p.value && <span className={p.augmented ? "text-augment" : "text-fg"}>{p.value}</span>}
          </span>
        ))}
        {item.corrupted && <span className={cx(PILL, "bg-bad/10 text-bad")}>{t("item.corrupted")}</span>}
        {item.unidentified && <span className={cx(PILL, "bg-surface-2")}>{t("item.unidentified")}</span>}
      </div>
      {rows.length > 0 && (
        <ul className="flex flex-col gap-1.5 border-t border-line pt-2">
          {rows.map(({ mod, searched, delta }, i) => (
            <li
              // biome-ignore lint/suspicious/noArrayIndexKey: an item can carry the same stat twice.
              key={`${mod.stat_id}-${i}`}
              className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-2.5"
              data-searched={searched}
            >
              <span className={cx("whitespace-pre-line", searched && "text-highlight-fg")}>{mod.text}</span>
              {delta !== null && <Delta value={delta} />}
              <RollInfo mod={mod} />
            </li>
          ))}
        </ul>
      )}
      {stats && missing.length > 0 && (
        <p className="border-t border-line pt-2 text-xs text-bad">
          {t("results.item.missing", { list: missing.join(", ") })}
        </p>
      )}
    </div>
  );
}

function Delta({ value }: { value: number }) {
  const { t } = useTranslation();
  if (value === 0) return <span className="text-xs text-muted">{t("results.item.same")}</span>;
  return (
    <span className={cx("font-mono text-xs tabular-nums", value > 0 ? "text-good" : "text-bad")}>
      {new Intl.NumberFormat(activeLocale(), { signDisplay: "always", maximumFractionDigits: 2 }).format(value)}
    </span>
  );
}

function RollInfo({ mod }: { mod: ListingMod_Serialize }) {
  const { t } = useTranslation();
  const ranges = mod.ranges.map((r) =>
    r.min === r.max
      ? formatAmount(r.min)
      : t("results.item.range", { min: formatAmount(r.min), max: formatAmount(r.max) }),
  );
  if (mod.tiers.length === 0 && ranges.length === 0) return null;
  return (
    <span className="col-start-1 text-[11px] text-muted">
      {mod.tiers.join(" + ")}
      {mod.tiers.length > 0 && ranges.length > 0 && " · "}
      {ranges.join(", ")}
    </span>
  );
}
