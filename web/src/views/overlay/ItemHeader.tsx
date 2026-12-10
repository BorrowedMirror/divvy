import { useTranslation } from "react-i18next";

import { RarityIcon, WarningIcon } from "@components/icons";
import { cx } from "@lib/cx";
import type { ParsedItem_Serialize, Rarity } from "@src/bindings";

const PILL = "inline-flex items-center gap-1 rounded-full px-1.5 py-0.5";

const RARITY_CLASS: Record<Rarity, string> = {
  normal: "text-rarity-normal",
  magic: "text-rarity-magic",
  rare: "text-rarity-rare",
  unique: "text-rarity-unique",
  currency: "text-rarity-currency",
  gem: "text-rarity-gem",
  other: "text-fg",
};

export function ItemHeader({ item }: { item: ParsedItem_Serialize }) {
  const { t } = useTranslation();
  const title = item.name ?? item.base_type;
  const facts: string[] = [];
  if (item.item_level !== null) facts.push(t("item.ilvl", { value: item.item_level }));
  if (item.quality !== null) facts.push(t("item.quality", { value: item.quality }));
  if (item.gem_level !== null) facts.push(t("item.gemLevel", { value: item.gem_level }));
  if (item.waystone_tier !== null) facts.push(t("item.waystoneTier", { value: item.waystone_tier }));
  if (item.stack_size) facts.push(t("item.stack", { current: item.stack_size.current, max: item.stack_size.max }));

  return (
    <div className="min-w-0" data-testid="item-header">
      <h1 className={cx("truncate text-base font-semibold leading-tight", RARITY_CLASS[item.rarity])} title={title}>
        {title}
      </h1>
      {item.name && <p className="truncate text-xs text-muted">{item.base_type}</p>}
      <div className="mt-2 flex flex-wrap items-center gap-1 text-xs text-muted">
        <span className="sr-only">{t("item.rarityLabel")}</span>
        <span className={cx(PILL, "bg-surface-2", RARITY_CLASS[item.rarity])}>
          <RarityIcon />
          {t(`rarity.${item.rarity}`)}
        </span>
        {facts.map((f) => (
          <span key={f} className={cx(PILL, "bg-surface-2")}>
            {f}
          </span>
        ))}
        {item.corrupted && (
          <span className={cx(PILL, "bg-bad/10 text-bad")}>
            <WarningIcon />
            {t("item.corrupted")}
          </span>
        )}
        {item.unidentified && <span className={cx(PILL, "bg-surface-2")}>{t("item.unidentified")}</span>}
      </div>
    </div>
  );
}
