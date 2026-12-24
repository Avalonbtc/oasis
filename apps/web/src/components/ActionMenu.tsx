import { useEffect, useRef, useState, type ReactNode } from 'react';
import { ChevronDown } from 'lucide-react';

export interface ActionMenuItem {
  id: string;
  label: string;
  hint?: string;
  icon?: ReactNode;
  danger?: boolean;
  disabled?: boolean;
  separator?: boolean;
  onSelect?: () => void;
}

interface ActionMenuProps {
  label: string;
  icon?: ReactNode;
  items: ActionMenuItem[];
  align?: 'left' | 'right';
  buttonClassName?: string;
  title?: string;
  disabled?: boolean;
}

export function ActionMenu({
  label,
  icon,
  items,
  align = 'left',
  buttonClassName = 'btn btn-sm',
  title,
  disabled = false,
}: ActionMenuProps) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;

    const handleMouseDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
      }
    };

    document.addEventListener('mousedown', handleMouseDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handleMouseDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [open]);

  return (
    <div ref={rootRef} className="action-menu" onClick={(e) => e.stopPropagation()}>
      <button
        type="button"
        className={buttonClassName}
        title={title}
        disabled={disabled}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={(e) => {
          e.stopPropagation();
          setOpen((v) => !v);
        }}
      >
        {icon}
        {label && <span>{label}</span>}
        {label && <ChevronDown size={12} style={{ opacity: 0.7 }} />}
      </button>

      {open && (
        <div className={`action-menu-panel ${align === 'right' ? 'align-right' : 'align-left'}`} role="menu">
          {items.map((item) => {
            if (item.separator) {
              return <div key={item.id} className="action-menu-sep" role="separator" />;
            }
            return (
              <button
                key={item.id}
                type="button"
                role="menuitem"
                disabled={item.disabled}
                className={`action-menu-item ${item.danger ? 'danger' : ''}`}
                onClick={(e) => {
                  e.stopPropagation();
                  setOpen(false);
                  item.onSelect?.();
                }}
              >
                {item.icon}
                <span className="action-menu-label">{item.label}</span>
                {item.hint && <span className="action-menu-hint">{item.hint}</span>}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
