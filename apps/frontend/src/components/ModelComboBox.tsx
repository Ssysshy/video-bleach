import { useMemo, type ReactElement } from "react";
import { AutoComplete, Tag } from "antd";
import type { ModelPreset } from "../model/presets";

interface ModelComboBoxProps {
  value?: string;
  onChange?: (val: string) => void;
  onSelect?: (val: string) => void;
  onBlur?: () => void;
  presets: ModelPreset[];
  remoteModels?: string[];
  placeholder?: string;
  style?: React.CSSProperties;
}

export function ModelComboBox({
  value,
  onChange,
  onSelect,
  onBlur,
  presets,
  remoteModels = [],
  placeholder,
  style,
}: ModelComboBoxProps): ReactElement {
  const options = useMemo(() => {
    const seen = new Set<string>();
    const list: { value: string; label: ReactElement }[] = [];

    for (const id of remoteModels) {
      if (!id || seen.has(id)) continue;
      seen.add(id);
      list.push({
        value: id,
        label: (
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8 }}>
            <span style={{ fontWeight: 500 }}>{id}</span>
            <Tag color="green" style={{ marginInlineEnd: 0 }}>
              账号已开通
            </Tag>
          </div>
        ),
      });
    }

    for (const preset of presets) {
      if (seen.has(preset.value)) continue;
      seen.add(preset.value);
      list.push({
        value: preset.value,
        label: (
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8 }}>
            <div>
              <div style={{ fontSize: 13, fontWeight: 500 }}>{preset.label}</div>
              <div style={{ fontSize: 11, color: "#647776" }}>{preset.value}</div>
            </div>
            <Tag color="cyan" style={{ marginInlineEnd: 0 }}>
              {preset.hint}
            </Tag>
          </div>
        ),
      });
    }
    return list;
  }, [presets, remoteModels]);

  return (
    <AutoComplete
      value={value}
      onChange={onChange}
      onSelect={(val) => onSelect?.(String(val))}
      onBlur={onBlur}
      options={options}
      placeholder={placeholder}
      style={{ width: "100%", ...style }}
      filterOption={(inputValue, option) =>
        (option?.value ?? "").toLowerCase().includes(inputValue.trim().toLowerCase())
      }
      allowClear
    />
  );
}
