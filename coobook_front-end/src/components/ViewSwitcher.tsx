export interface ViewSwitcherOption<Value extends string> {
  value: Value;
  label: string;
}

export default function ViewSwitcher<Value extends string>({
  label,
  value,
  options,
  onChange,
  hrefFor,
}: {
  label: string;
  value: Value;
  options: readonly ViewSwitcherOption<Value>[];
  onChange: (value: Value) => void;
  /** Makes each option a real link, so it also works before the page's script has loaded. */
  hrefFor?: (value: Value) => string;
}) {
  return (
    <div className="view-switcher" role="group" aria-label={label}>
      {options.map((option) => {
        const selected = value === option.value;
        const className = selected ? "view-switcher__option is-selected" : "view-switcher__option";
        return hrefFor ? (
          <a
            className={className}
            key={option.value}
            href={hrefFor(option.value)}
            aria-current={selected ? "page" : undefined}
            onClick={(event) => {
              if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
              event.preventDefault();
              onChange(option.value);
            }}
          >
            {option.label}
          </a>
        ) : (
          <button
            className={className}
            type="button"
            key={option.value}
            aria-pressed={selected}
            onClick={() => onChange(option.value)}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}
