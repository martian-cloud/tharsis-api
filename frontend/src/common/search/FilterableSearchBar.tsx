import CheckIcon from '@mui/icons-material/Check';
import ClearIcon from '@mui/icons-material/Clear';
import CloseIcon from '@mui/icons-material/Close';
import SearchIcon from '@mui/icons-material/Search';
import { Box, ButtonBase, IconButton, InputBase, ListSubheader, Paper, Popper, PopperProps, SxProps, Theme, Tooltip, Typography } from '@mui/material';
import { Fragment, KeyboardEvent, MouseEvent, ReactNode, Ref, useEffect, useId, useMemo, useReducer, useRef, useState } from 'react';
import * as controller from './searchBarController';
import { BarView, Outcome } from './searchBarController';
import { buildItems, Item, itemDescription, itemKey, itemLabel, sectionOf } from './searchBarItems';
import { INITIAL_SEARCH_BAR_STATE, searchBarReducer } from './searchBarState';
import {
    availableFields, chipText, excludes, fieldOperators, operatorLabel, SearchConfig, searchConfigErrors, SearchField, SearchOption,
} from './searchFields';

// How long a field's search waits after typing stops.
const SEARCH_DELAY_MS = 300;
// How far PageUp and PageDown move the highlight, as in MUI's Autocomplete.
const PAGE_SIZE = 5;

// PopperInstance is Popper.js's instance, which MUI's Popper hands to popperRef.
type PopperInstance = NonNullable<PopperProps['popperRef']> extends Ref<infer T> ? T : never;

interface Props<F, C> {
    config: SearchConfig<F, C>
    value: F
    onChange: (value: F) => void
    // context is what the bar offers: the fields, and the values of its list fields. It is compared shallowly, so it
    // needn't be memoized.
    context: C
    placeholder: string
    // aria-label names the input.
    'aria-label': string
    // hintText is shown under the fields, to say what can be typed.
    hintText: string
    // errors are the caller's own, such as why filters in the URL weren't used. They show unless typed text has errors
    // of its own.
    errors?: string[]
    sx?: SxProps<Theme>
    className?: string
}

function shallowEqual<T>(a: T, b: T): boolean {
    if (Object.is(a, b)) {
        return true;
    }
    if (typeof a !== 'object' || typeof b !== 'object' || a === null || b === null) {
        return false;
    }
    const keys = Object.keys(a) as (keyof T)[];
    return keys.length === Object.keys(b).length && keys.every(key => Object.is(a[key], b[key]));
}

// useShallowStable keeps one identity for a value while it is shallowly equal, so a context rebuilt on every render
// doesn't restart searches or recompute the fields.
function useShallowStable<T>(value: T): T {
    const [stable, setStable] = useState(value);
    const equal = shallowEqual(stable, value);
    if (!equal) {
        setStable(value);
    }
    return equal ? stable : value;
}

// useFieldSearch runs the search of the field being set once typing stops. Text the field can't match isn't sent.
function useFieldSearch<F, C>(field: SearchField<F, C> | null, text: string, context: C) {
    const suggestions = field?.suggestions.kind === 'search' ? field.suggestions : null;
    const spec = suggestions?.search;
    const typed = text.trim();
    // null searches nothing.
    const search = !spec || (!typed && !spec.searchesEmpty) || suggestions?.noMatchReason?.(typed) ? null : typed;
    const [result, setResult] = useState<{ spec?: unknown, search: string | null, options: SearchOption[] }>({ search: null, options: [] });

    useEffect(() => {
        if (!spec || search === null) {
            return;
        }
        let subscription: { unsubscribe: () => void } | undefined;
        const timer = setTimeout(() => {
            subscription = spec.run(search, context).subscribe({
                next: options => setResult({ spec, search, options }),
                error: () => setResult({ spec, search, options: [] }),
            });
        }, SEARCH_DELAY_MS);

        // Unsubscribing aborts a search the text has moved on from.
        return () => {
            clearTimeout(timer);
            subscription?.unsubscribe();
        };
    }, [spec, search, context]);

    // Results are for the field and text they were searched with; anything else is still loading.
    const current = result.spec === spec && result.search === search;
    return { options: current ? result.options : [], loading: search !== null && !current };
}

// emptyMessage says why there are no suggestions, and what to type instead.
function emptyMessage<F, C>(config: SearchConfig<F, C>, pending: SearchField<F, C> | null, operator: string, text: string, searchLoading: boolean): string {
    const typed = text.trim();
    if (!pending) {
        if (typed.includes(':')) {
            return 'Press Enter to apply';
        }
        const match = config.freeText?.match;
        return match ? `No fields or ${match.many} match` : 'No fields match';
    }
    const suggestions = pending.suggestions;
    switch (suggestions.kind) {
        case 'search':
            if (!typed && suggestions.search.prompt) {
                return suggestions.search.prompt;
            }
            return suggestions.noMatchReason?.(typed) ?? (searchLoading ? 'Searching…' : suggestions.search.noMatches);
        case 'freeForm':
            return (typed && pending.validate?.(typed, operator)) || `Type ${suggestions.hint} and press Enter`;
        default:
            return 'No values match';
    }
}

type ChipPart = 'field' | 'operator' | 'values';

// Segment is one part of a chip, a button when it can be clicked to edit that part.
function Segment({ label, onClick, sx, children }: {
    label?: string
    onClick?: (event: MouseEvent<HTMLElement>) => void
    sx?: SxProps<Theme>
    children: ReactNode
}) {
    const styles: SxProps<Theme> = [
        {
            display: 'inline-flex', alignItems: 'center', px: 1, py: 0.5, minWidth: 0, fontSize: 'inherit', whiteSpace: 'nowrap',
            '&.Mui-focusVisible': { outline: theme => `2px solid ${theme.palette.primary.main}`, outlineOffset: -2 },
        },
        ...(Array.isArray(sx) ? sx : [sx]),
    ];
    return onClick
        ? <ButtonBase onClick={onClick} aria-label={label} sx={styles}>{children}</ButtonBase>
        : <Box component="span" sx={styles}>{children}</Box>;
}

// FilterChip shows a field's filter as separate segments: its field, its operator and its values, each of which can
// be clicked to edit it. Without values it is the field being set, with its operator once chosen. index places a
// filter's chip for the arrow keys, which move between chips as in MUI's Autocomplete.
function FilterChip<F, C>({ field, selected, operator, showOperator = true, active, index, onEdit, onRemove, onKeyDown }: {
    field: SearchField<F, C>
    selected: SearchOption[]
    operator: string
    showOperator?: boolean
    active: boolean
    index?: number
    onEdit?: (part: ChipPart) => void
    onRemove?: () => void
    onKeyDown?: (event: KeyboardEvent<HTMLElement>) => void
}) {
    const text = chipText(field, selected, operator);
    const excluded = excludes(field, operator);
    const choosesOperator = fieldOperators(field).length > 1;
    const edit = (part: ChipPart) => onEdit && ((event: MouseEvent<HTMLElement>) => {
        event.stopPropagation();
        onEdit(part);
    });
    return (
        <Box
            component="span"
            data-chip-index={index}
            onKeyDown={onKeyDown}
            sx={{
                display: 'inline-flex',
                alignItems: 'stretch',
                maxWidth: '100%',
                gap: '1px',
                borderRadius: 1,
                overflow: 'hidden',
                fontSize: 13,
                outline: theme => active ? `1px solid ${theme.palette.primary.main}` : 'none',
            }}
        >
            <Segment label={`Edit filter ${text.title}`} onClick={edit('field')} sx={{ bgcolor: 'action.selected', fontWeight: 500 }}>
                {text.title}
            </Segment>
            {showOperator && text.operator && <Segment
                label={choosesOperator ? `Change operator ${text.operator}` : `Edit filter ${text.title}`}
                onClick={edit(choosesOperator ? 'operator' : 'values')}
                // "is not" reads stronger, so a chip that leaves results out stands apart.
                sx={{ bgcolor: 'action.selected', color: excluded ? 'text.primary' : 'text.secondary', fontWeight: excluded ? 600 : 400 }}
            >
                {text.operator}
            </Segment>}
            {selected.length > 0 && <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', minWidth: 0, bgcolor: 'action.hover' }}>
                <Segment label={`Edit values ${text.values}`} onClick={edit('values')} sx={{ pr: 0.5, color: 'primary.light' }}>
                    <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{text.values}</Box>
                </Segment>
                {onRemove && <IconButton
                    size="small"
                    aria-label={`Remove filter ${text.title}`}
                    onClick={event => {
                        // Removing a filter from a closed bar shouldn't open it.
                        event.stopPropagation();
                        onRemove();
                    }}
                    sx={{ p: 0.25, mr: 0.25 }}
                >
                    <CloseIcon sx={{ fontSize: 14 }} />
                </IconButton>}
            </Box>}
        </Box>
    );
}

const SUBHEADER = { px: 1, lineHeight: '32px', fontSize: 12, fontWeight: 500, color: 'text.secondary', bgcolor: 'transparent' } as const;

// SuggestionList lists the suggestions. An option is selected while it is one of the field's values or a quick
// filter that is on.
function SuggestionList<F, C>({ items, active, pending, heading, hintText, multiselect, listboxId, optionId, empty, onHover, onActivate }: {
    items: Item<F, C>[]
    active: number
    pending: SearchField<F, C> | null
    heading: string
    hintText: string
    multiselect: boolean
    listboxId: string
    optionId: (index: number) => string
    empty: string
    onHover: (index: number) => void
    onActivate: (item: Item<F, C>) => void
}) {
    const monospace = pending?.suggestions.kind === 'list' && pending.suggestions.monospaceDescriptions;
    // Several values, or several quick filters, can be chosen at once.
    const multiselectable = multiselect || items.some(item => item.kind === 'quickFilter');
    return (
        <Paper elevation={8} sx={{ maxHeight: 340, overflowY: 'auto' }}>
            {items.length === 0 && <ListSubheader component="div" disableSticky sx={SUBHEADER}>{heading}</ListSubheader>}
            <Box component="ul" role="listbox" id={listboxId} aria-multiselectable={multiselectable || undefined} sx={{ listStyle: 'none', m: 0, p: 0.5, pt: 0 }}>
                {items.map((item, index) => {
                    const description = itemDescription(item);
                    const section = sectionOf(item, heading);
                    const startsSection = index === 0 || sectionOf(items[index - 1], heading) !== section;
                    return (
                        <Fragment key={itemKey(item)}>
                            {startsSection && <ListSubheader
                                component="li"
                                role="presentation"
                                disableSticky
                                sx={index > 0 ? { ...SUBHEADER, mt: 0.5, borderTop: 1, borderColor: 'divider' } : SUBHEADER}
                            >
                                {section}
                            </ListSubheader>}
                            {/* As in MUI's Autocomplete, aria-selected marks the chosen values and the highlight is the
                                input's active descendant. */}
                            <Box
                                component="li"
                                id={optionId(index)}
                                role="option"
                                className={index === active ? 'Mui-focused' : undefined}
                                aria-selected={'checked' in item ? item.checked : false}
                                onMouseEnter={() => onHover(index)}
                                onClick={() => onActivate(item)}
                                sx={{
                                    display: 'flex',
                                    alignItems: 'center',
                                    gap: 1,
                                    px: 1,
                                    py: 0.75,
                                    borderRadius: 1,
                                    cursor: 'pointer',
                                    '&.Mui-focused': { bgcolor: 'action.hover' },
                                }}
                            >
                                {/* Values and operators keep a column for the check; quick filters show it on the right,
                                    so their labels line up with the fields below them. */}
                                {'checked' in item && item.kind !== 'quickFilter' && <CheckIcon sx={{ fontSize: 16, visibility: item.checked ? 'visible' : 'hidden', color: 'primary.main' }} />}
                                <Typography variant="body2" sx={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                    {itemLabel(item)}
                                </Typography>
                                {description && <Typography variant="caption" color="textSecondary" sx={{ ml: 'auto', flexShrink: 0, fontFamily: monospace || item.kind === 'operator' ? 'monospace' : undefined }}>{description}</Typography>}
                                {item.kind === 'quickFilter' && item.checked && <CheckIcon sx={{ ml: 'auto', fontSize: 16, color: 'primary.main' }} />}
                            </Box>
                        </Fragment>
                    );
                })}
            </Box>
            {items.length === 0 && <Typography variant="body2" color="textSecondary" sx={{ px: 1.5, pb: 1.25 }}>{empty}</Typography>}
            {!pending && <Typography variant="caption" color="textSecondary" component="div" sx={{ px: 1.5, py: 1, borderTop: 1, borderColor: 'divider' }}>
                {hintText}
            </Typography>}
            {multiselect && <Typography variant="caption" color="textSecondary" component="div" sx={{ px: 1.5, py: 1, borderTop: 1, borderColor: 'divider' }}>
                Choose any number of values. Press Escape when done.
            </Typography>}
        </Paper>
    );
}

// FilterableSearchBar builds filters as chips from one input. It only renders: the behaviour lives in searchBarController
// so it can be tested without a DOM.
function FilterableSearchBar<F, C>({
    config, value, onChange, context: unstableContext, placeholder, 'aria-label': ariaLabel, hintText, errors: callerErrors = [], sx, className,
}: Props<F, C>) {
    const context = useShallowStable(unstableContext);
    const fields = useMemo(() => availableFields(config.fields, context), [config.fields, context]);

    useEffect(() => {
        if (import.meta.env.DEV) {
            searchConfigErrors(config).forEach(error => console.error(`FilterableSearchBar ${ariaLabel}: ${error}`));
        }
    }, [config, ariaLabel]);

    const [state, dispatch] = useReducer(searchBarReducer, INITIAL_SEARCH_BAR_STATE);
    const { open, pendingKey, choosingOperator, text } = state;
    const errors = state.errors.length > 0 ? state.errors : callerErrors;
    const inputRef = useRef<HTMLInputElement>(null);
    // The bar and its errors anchor the suggestions, which take its width and open below the errors so they stay in
    // sight.
    const [root, setRoot] = useState<HTMLDivElement | null>(null);
    const popperRef = useRef<PopperInstance>(null);
    // Set by the arrow keys, so only keyboard moves scroll the list; scrolling on hover would move it under the
    // pointer.
    const scrollToActive = useRef(false);
    const id = useId();

    const pending = fields.find(field => field.key === pendingKey) ?? null;
    const fieldSearch = useFieldSearch(pending, text, context);
    const chips = controller.chipsOf(fields, value, context);
    const pendingChip = chips.find(chip => chip.field.key === pendingKey);
    const pendingOperator = controller.pendingOperatorOf(pending, state, value, context);

    const items = useMemo(() => buildItems({
        config, fields, filters: value, context, pending, choosingOperator, pendingOperator, text, searchOptions: fieldSearch.options,
    }), [config, fields, value, context, pending, choosingOperator, pendingOperator, text, fieldSearch.options]);

    // Search results can arrive after the highlight moved, so it is clamped to what the list now holds.
    const active = Math.max(Math.min(state.highlight, items.length - 1), 0);

    // Popper places itself only when opened or scrolled, so it moves once errors change the anchor's height.
    const errorText = errors.join(' · ');
    useEffect(() => {
        popperRef.current?.update();
    }, [errorText]);

    useEffect(() => {
        if (scrollToActive.current) {
            scrollToActive.current = false;
            document.getElementById(`${id}-option-${active}`)?.scrollIntoView({ block: 'nearest' });
        }
    }, [active, id]);

    const view: BarView<F, C> = { config, fields, filters: value, context, state, pending, pendingOperator, items, active };

    const focus = () => inputRef.current?.focus();

    // run reports the filters a handler changed and applies its action to the bar.
    const run = (outcome: Outcome<F>) => {
        if (outcome.filters !== undefined && outcome.filters !== value) {
            onChange(outcome.filters);
        }
        if (outcome.action) {
            dispatch(outcome.action);
        }
    };

    // focusChip focuses a filter's chip by its index, or the input past the last one.
    const focusChip = (index: number) => {
        const chip = root?.querySelector<HTMLElement>(`[data-chip-index="${index}"] button`);
        if (chip) {
            chip.focus();
        } else {
            focus();
        }
    };

    const highlight = (index: number) => {
        scrollToActive.current = true;
        dispatch({ type: 'highlight', index: open ? Math.max(Math.min(index, items.length - 1), 0) : active });
    };

    const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
        // Keys pressed while an IME composes text, such as Enter to accept a word, are the IME's.
        if (event.nativeEvent.isComposing) {
            return;
        }
        switch (event.key) {
            case 'ArrowDown':
                event.preventDefault();
                highlight(active + 1);
                return;
            case 'ArrowUp':
                event.preventDefault();
                highlight(active - 1);
                return;
            case 'PageDown':
                event.preventDefault();
                highlight(active + PAGE_SIZE);
                return;
            case 'PageUp':
                event.preventDefault();
                highlight(active - PAGE_SIZE);
                return;
            case 'Home':
            case 'End':
                // Typed text keeps Home and End to move the caret.
                if (!text && open) {
                    event.preventDefault();
                    highlight(event.key === 'Home' ? 0 : items.length - 1);
                }
                return;
            case 'ArrowLeft':
                if (chips.length > 0 && event.currentTarget.selectionStart === 0 && event.currentTarget.selectionEnd === 0) {
                    event.preventDefault();
                    focusChip(chips.length - 1);
                }
                return;
            case 'Enter':
                event.preventDefault();
                run(controller.enter(view));
                return;
            case 'Escape':
                dispatch({ type: pending ? 'finishField' : 'close' });
                return;
            case 'Backspace':
                if (!text) {
                    run(controller.backspace(view));
                }
        }
    };

    const listboxId = `${id}-suggestions`;
    const errorsId = `${id}-errors`;
    const optionId = (index: number) => `${id}-option-${index}`;
    const heading = !pending
        ? 'Filter by'
        : choosingOperator ? pending.title : `${pending.title} ${operatorLabel(pending, pendingOperator, pending.multiple)}`;

    return (
        <Box
            ref={setRoot}
            className={className}
            sx={sx}
            // Presses inside the bar, including its suggestions, keep focus in the input, so only leaving the bar, by
            // click or Tab, closes it. React passes the suggestions' events up through their portal.
            onMouseDown={event => {
                if (event.target !== inputRef.current) {
                    event.preventDefault();
                }
            }}
            onBlur={event => {
                if (open && !event.currentTarget.contains(event.relatedTarget as HTMLElement | null)) {
                    dispatch({ type: 'close' });
                }
            }}
        >
            <Box
                onClick={() => {
                    dispatch({ type: 'open' });
                    focus();
                }}
                sx={{
                    display: 'flex',
                    flexWrap: 'wrap',
                    alignItems: 'center',
                    gap: 0.75,
                    minHeight: 40,
                    px: 1,
                    py: 0.5,
                    border: 1,
                    borderColor: open ? 'primary.main' : errors.length > 0 ? 'error.main' : 'divider',
                    borderRadius: 1,
                    cursor: 'text',
                }}
            >
                <SearchIcon fontSize="small" sx={{ color: 'text.secondary' }} />
                {chips.map((chip, index) => (
                    <FilterChip
                        key={chip.field.key}
                        index={index}
                        field={chip.field}
                        selected={chip.selected}
                        operator={chip.operator}
                        active={pendingKey === chip.field.key}
                        onEdit={part => {
                            run(controller.startField(view, chip.field, part === 'values'));
                            focus();
                        }}
                        onRemove={() => run(controller.clearField(view, chip.field))}
                        onKeyDown={event => {
                            switch (event.key) {
                                case 'ArrowLeft':
                                    event.preventDefault();
                                    focusChip(Math.max(index - 1, 0));
                                    return;
                                case 'ArrowRight':
                                    event.preventDefault();
                                    focusChip(index + 1);
                                    return;
                                case 'Backspace':
                                case 'Delete':
                                    event.preventDefault();
                                    run(controller.clearField(view, chip.field));
                                    focus();
                            }
                        }}
                    />
                ))}
                {pending && !pendingChip && <FilterChip
                    field={pending}
                    selected={[]}
                    operator={pendingOperator}
                    showOperator={!choosingOperator}
                    active
                />}
                <InputBase
                    inputRef={inputRef}
                    value={text}
                    onChange={event => run(controller.typeText(view, event.target.value))}
                    onFocus={() => dispatch({ type: 'open' })}
                    onKeyDown={onKeyDown}
                    placeholder={pending ? (choosingOperator ? 'Operator…' : 'Value…') : chips.length > 0 ? '' : placeholder}
                    sx={{ flex: 1, minWidth: 120, fontSize: 14 }}
                    inputProps={{
                        role: 'combobox',
                        'aria-label': ariaLabel,
                        'aria-expanded': open,
                        'aria-controls': listboxId,
                        'aria-autocomplete': 'list',
                        'aria-activedescendant': open && items[active] ? optionId(active) : undefined,
                        'aria-invalid': errors.length > 0,
                        'aria-describedby': errors.length > 0 ? errorsId : undefined,
                    }}
                />
                {chips.length > 0 && <Tooltip title="Clear filters">
                    <IconButton
                        size="small"
                        aria-label="Clear filters"
                        onClick={event => {
                            event.stopPropagation();
                            run(controller.clearAll(view));
                        }}
                    >
                        <ClearIcon fontSize="small" />
                    </IconButton>
                </Tooltip>}
            </Box>

            {errors.length > 0 && <Typography id={errorsId} variant="caption" color="error" component="div" sx={{ mt: 0.5 }}>{errorText}</Typography>}

            {/* A Popper keeps the suggestions from being clipped by a parent that hides its overflow. */}
            <Popper
                open={open && !!root}
                anchorEl={root}
                popperRef={popperRef}
                placement="bottom-start"
                modifiers={[{ name: 'offset', options: { offset: [0, 4] } }]}
                sx={{ zIndex: theme => theme.zIndex.modal, width: root?.offsetWidth }}
            >
                <SuggestionList
                    items={items}
                    active={active}
                    pending={pending}
                    heading={heading}
                    hintText={hintText}
                    multiselect={!!pending?.multiple && !choosingOperator}
                    listboxId={listboxId}
                    optionId={optionId}
                    empty={emptyMessage(config, pending, pendingOperator, text, fieldSearch.loading)}
                    onHover={index => {
                        scrollToActive.current = false;
                        dispatch({ type: 'highlight', index });
                    }}
                    onActivate={item => {
                        focus();
                        run(controller.activate(view, item));
                    }}
                />
            </Popper>
        </Box>
    );
}

export default FilterableSearchBar;
