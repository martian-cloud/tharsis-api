import CheckIcon from '@mui/icons-material/Check';
import ClearIcon from '@mui/icons-material/Clear';
import CloseIcon from '@mui/icons-material/Close';
import SearchIcon from '@mui/icons-material/Search';
import { Box, ButtonBase, IconButton, InputBase, Paper, Tooltip, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { KeyboardEvent, useContext, useEffect, useId, useMemo, useReducer, useRef, useState } from 'react';
import { useRelayEnvironment } from 'react-relay/hooks';
import { fetchQuery, Subscription } from 'relay-runtime';
import { AuditEventFilterState } from './AuditEventFilters';
import { parseAuditEventQuery } from './auditEventQuery';
import { INITIAL_SEARCH_BAR_STATE, searchBarReducer } from './auditEventSearchBarState';
import {
    availableFields, chipText, fieldByKey, matchingActions, matchingOptions, SearchContext, SearchField, SearchOption,
} from './auditEventSearchFields';
import { useAuditEventActions } from './useAuditEventActions';
import { UserContext } from '../../UserContext';
import { AuditEventSearchBarActorsQuery } from './__generated__/AuditEventSearchBarActorsQuery.graphql';

// The number of actions offered while typing before a field is chosen.
const ACTIONS_SUGGESTED = 5;
// How long the actor search waits after typing stops.
const ACTOR_SEARCH_DELAY_MS = 300;

interface Props {
    value: AuditEventFilterState
    onChange: (value: AuditEventFilterState) => void
    // actorGroupPath is the group whose service accounts the actor search finds; null searches users only.
    actorGroupPath: string | null
    // descendantsLabel, when set, offers to leave out the namespace's descendants.
    descendantsLabel?: string
}

// Item is one row of the suggestions: a field to filter by, a value of the field being set, the text as typed
// for a free-form field, every action matching the text, or one action to filter by straight away.
type Item =
    | { kind: 'field', field: SearchField }
    | { kind: 'value', field: SearchField, option: SearchOption, checked: boolean }
    | { kind: 'freeForm', field: SearchField, text: string }
    | { kind: 'allActions', text: string, options: SearchOption[] }
    | { kind: 'action', option: SearchOption };

const itemKey = (item: Item) => {
    switch (item.kind) {
        case 'field': return `field:${item.field.key}`;
        case 'value': return `value:${item.option.value}`;
        case 'freeForm': return 'freeForm';
        case 'allActions': return 'allActions';
        case 'action': return `action:${item.option.value}`;
    }
};

const itemLabel = (item: Item) => {
    switch (item.kind) {
        case 'field': return item.field.title;
        case 'freeForm': return `Use “${item.text}”`;
        case 'allActions': return `All actions matching “${item.text}”`;
        default: return item.option.label;
    }
};

const itemDescription = (item: Item) => {
    switch (item.kind) {
        case 'action': return 'action';
        case 'allActions': return `${item.options.length} actions`;
        case 'value': return item.option.description;
        default: return undefined;
    }
};

// useActorSearch searches users, and the group's service accounts, whose names match text, once typing stops.
function useActorSearch(text: string | null, groupPath: string | null) {
    const environment = useRelayEnvironment();
    const [result, setResult] = useState<{ search: string, options: SearchOption[] }>({ search: '', options: [] });
    const search = text?.trim() ?? '';

    useEffect(() => {
        if (!search) {
            return;
        }

        let subscription: Subscription | undefined;
        const timer = setTimeout(() => {
            subscription = fetchQuery<AuditEventSearchBarActorsQuery>(environment, graphql`
                query AuditEventSearchBarActorsQuery($search: String!, $groupPath: String!, $hasGroup: Boolean!) {
                    users(first: 50, search: $search) {
                        edges {
                            node {
                                id
                                username
                            }
                        }
                    }
                    group(fullPath: $groupPath) @include(if: $hasGroup) {
                        serviceAccounts(first: 50, search: $search, includeInherited: true) {
                            edges {
                                node {
                                    id
                                    resourcePath
                                }
                            }
                        }
                    }
                }
            `, { search, groupPath: groupPath ?? '', hasGroup: !!groupPath }, { fetchPolicy: 'network-only' })
                .subscribe({
                    next: response => {
                        const users = response.users.edges?.flatMap(edge => edge?.node
                            ? [{ value: edge.node.id, label: edge.node.username, description: 'user' }] : []) ?? [];
                        const serviceAccounts = response.group?.serviceAccounts.edges?.flatMap(edge => edge?.node
                            ? [{ value: edge.node.id, label: edge.node.resourcePath, description: 'service account' }] : []) ?? [];
                        setResult({ search, options: [...users, ...serviceAccounts] });
                    },
                    error: () => setResult({ search, options: [] }),
                });
        }, ACTOR_SEARCH_DELAY_MS);

        // Unsubscribing aborts a search the text has moved on from.
        return () => {
            clearTimeout(timer);
            subscription?.unsubscribe();
        };
    }, [search, groupPath, environment]);

    // Results are for the text they were searched with; anything else is still loading.
    const current = result.search === search;
    return { options: current ? result.options : [], loading: !!search && !current };
}

// emptyMessage says why there are no suggestions, and what to type instead.
function emptyMessage(pending: SearchField | null, text: string, actorSearchLoading: boolean): string {
    const typed = text.trim();
    if (!pending) {
        return typed.includes(':') ? 'Press Enter to apply' : 'No fields or actions match';
    }
    switch (pending.suggestions) {
        case 'actorSearch':
            if (!typed) {
                return 'Type to search users and service accounts, or paste a global ID or TRN';
            }
            return pending.noMatchReason?.(typed) ?? (actorSearchLoading ? 'Searching…' : 'No users or service accounts match');
        case 'freeForm':
            return (typed && pending.validate?.(typed)) || `Type ${pending.freeFormHint} and press Enter`;
        default:
            return 'No values match';
    }
}

function Chip({ field, selected, active, onEdit, onRemove }: {
    field: SearchField
    selected: SearchOption[]
    active: boolean
    onEdit: () => void
    onRemove: () => void
}) {
    const text = chipText(field, selected);
    return (
        <Box
            component="span"
            sx={{
                display: 'inline-flex',
                alignItems: 'center',
                maxWidth: '100%',
                borderRadius: 1,
                border: 1,
                borderColor: active ? 'primary.main' : 'divider',
                bgcolor: 'action.hover',
                fontSize: 13,
            }}
        >
            <ButtonBase
                onClick={event => {
                    event.stopPropagation();
                    onEdit();
                }}
                aria-label={`Edit filter ${text.title} ${text.operator} ${text.values}`}
                sx={{ px: 1, py: 0.25, gap: 0.5, minWidth: 0, borderRadius: 1, fontSize: 'inherit', justifyContent: 'flex-start' }}
            >
                <Box component="span" sx={{ fontWeight: 500 }}>{text.title}</Box>
                <Box component="span" color="text.secondary">{text.operator}</Box>
                <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', color: 'primary.light' }}>{text.values}</Box>
            </ButtonBase>
            <IconButton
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
            </IconButton>
        </Box>
    );
}

function SuggestionList({ items, active, pending, listboxId, optionId, empty, onHover, onActivate }: {
    items: Item[]
    active: number
    pending: SearchField | null
    listboxId: string
    optionId: (index: number) => string
    empty: string
    onHover: (index: number) => void
    onActivate: (item: Item) => void
}) {
    return (
        <Paper
            elevation={8}
            sx={{ position: 'absolute', top: '100%', left: 0, right: 0, mt: 0.5, zIndex: theme => theme.zIndex.modal, maxHeight: 340, overflowY: 'auto' }}
        >
            <Typography variant="overline" color="textSecondary" component="div" sx={{ px: 1.5, pt: 1, lineHeight: 1.5 }}>
                {pending ? `${pending.title} is${pending.multiple ? ' one of' : ''}` : 'Filter by'}
            </Typography>
            <Box component="ul" role="listbox" id={listboxId} aria-multiselectable={pending?.multiple} sx={{ listStyle: 'none', m: 0, p: 0.5 }}>
                {items.map((item, index) => {
                    const description = itemDescription(item);
                    return (
                        <Box
                            component="li"
                            key={itemKey(item)}
                            id={optionId(index)}
                            role="option"
                            aria-selected={item.kind === 'value' ? item.checked : index === active}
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
                                bgcolor: index === active ? 'action.hover' : 'transparent',
                            }}
                        >
                            {item.kind === 'value' && <CheckIcon sx={{ fontSize: 16, visibility: item.checked ? 'visible' : 'hidden', color: 'primary.main' }} />}
                            <Typography variant="body2" sx={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                {itemLabel(item)}
                            </Typography>
                            {description && <Typography variant="caption" color="textSecondary" sx={{ ml: 'auto', flexShrink: 0, fontFamily: pending?.key === 'action' ? 'monospace' : undefined }}>{description}</Typography>}
                        </Box>
                    );
                })}
            </Box>
            {items.length === 0 && <Typography variant="body2" color="textSecondary" sx={{ px: 1.5, pb: 1.25 }}>{empty}</Typography>}
            {!pending && <Typography variant="caption" color="textSecondary" component="div" sx={{ px: 1.5, py: 1, borderTop: 1, borderColor: 'divider' }}>
                Or type key:value terms such as result:denied and press Enter.
            </Typography>}
            {pending?.multiple && <Typography variant="caption" color="textSecondary" component="div" sx={{ px: 1.5, py: 1, borderTop: 1, borderColor: 'divider' }}>
                Choose any number of values. Press Backspace or Escape when done.
            </Typography>}
        </Paper>
    );
}

// AuditEventSearchBar filters audit events from one input, as tokens: choose a field, then its values, and each
// field becomes a chip such as "Result is one of failure, denied". Values within a field are ORed and the fields
// are ANDed. It is the view's only filter control besides the time range and, in the admin feed, the group. Typed
// key:value text such as "result:denied" is applied on Enter.
function AuditEventSearchBar({ value, onChange, actorGroupPath, descendantsLabel }: Props) {
    const catalogActions = useAuditEventActions();
    const user = useContext(UserContext);
    // The API lets only system admins in admin mode search by IP.
    const ipSearch = !!user.admin && !!user.adminModeEnabled;
    const context: SearchContext = useMemo(() => ({ catalogActions, descendantsLabel, ipSearch }), [catalogActions, descendantsLabel, ipSearch]);
    const fields = useMemo(() => availableFields(context), [context]);

    const [state, dispatch] = useReducer(searchBarReducer, INITIAL_SEARCH_BAR_STATE);
    const { open, pendingKey, text, errors } = state;
    const inputRef = useRef<HTMLInputElement>(null);
    const id = useId();

    const pending = pendingKey ? fieldByKey(pendingKey) : null;
    // Text the actor search can't match, such as a UUID, isn't sent to it.
    const actorSearchable = pending?.suggestions === 'actorSearch' && !pending.noMatchReason?.(text.trim());
    const actorSearch = useActorSearch(actorSearchable ? text : null, actorGroupPath);

    const chips = fields
        .map(field => ({ field, selected: field.selected(value, context) }))
        .filter(chip => chip.selected.length > 0);

    const items: Item[] = useMemo(() => {
        const typed = text.trim();
        if (!pending) {
            const needle = typed.toLowerCase();
            const matchingFields: Item[] = fields
                .filter(field => field.title.toLowerCase().includes(needle))
                .map(field => ({ kind: 'field', field }));
            if (needle.length < 2 || needle.includes(':')) {
                return matchingFields;
            }
            const actions = matchingActions(catalogActions, needle);
            const allActions: Item[] = actions.length > 1 ? [{ kind: 'allActions', text: typed, options: actions }] : [];
            return [...matchingFields, ...allActions, ...actions.slice(0, ACTIONS_SUGGESTED).map(option => ({ kind: 'action' as const, option }))];
        }

        const selected = pending.selected(value, context).map(option => option.value);
        const valueItem = (option: SearchOption): Item => ({ kind: 'value', field: pending, option, checked: selected.includes(option.value) });
        // A global ID or TRN is offered as typed, ahead of any search results.
        const typedItems: Item[] = typed && !pending.validate?.(typed) ? [{ kind: 'freeForm', field: pending, text: typed }] : [];
        switch (pending.suggestions) {
            case 'list':
                return matchingOptions(pending.options?.(context) ?? [], text).map(valueItem);
            case 'actorSearch':
                return [...typedItems, ...actorSearch.options.map(valueItem)];
            default:
                return typedItems;
        }
    }, [pending, text, fields, catalogActions, value, context, actorSearch.options]);

    // Search results can arrive after the highlight moved, so it is clamped to what the list now holds.
    const active = Math.max(Math.min(state.highlight, items.length - 1), 0);

    const focus = () => inputRef.current?.focus();

    const openBar = () => {
        dispatch({ type: 'open' });
        focus();
    };

    const startField = (field: SearchField) => {
        dispatch({ type: 'startField', key: field.key });
        focus();
    };

    const clearField = (field: SearchField) => {
        onChange(field.clear(value));
        dispatch({ type: 'fieldCleared', key: field.key });
    };

    const clearAll = () => {
        onChange(fields.reduce((filters, field) => field.clear(filters), value));
        dispatch({ type: 'allCleared' });
    };

    const activate = (item: Item) => {
        focus();
        switch (item.kind) {
            case 'field':
                dispatch({ type: 'startField', key: item.field.key });
                return;
            case 'action':
                onChange(fieldByKey('action').add(value, item.option));
                dispatch({ type: 'clearText' });
                return;
            case 'allActions': {
                const action = fieldByKey('action');
                onChange(item.options.reduce((filters, option) => action.add(filters, option), value));
                dispatch({ type: 'clearText' });
                return;
            }
            case 'freeForm':
                onChange(item.field.add(value, { value: item.text, label: item.text }));
                dispatch({ type: 'finishField' });
                return;
            case 'value':
                onChange(item.checked && item.field.multiple ? item.field.remove(value, item.option) : item.field.add(value, item.option));
                // A field with several values stays open for the next; one with a single value is done.
                dispatch({ type: item.field.multiple ? 'clearText' : 'finishField' });
        }
    };

    // submitText applies typed text as a query: key:value terms, or words matched to action names.
    const submitText = () => {
        const parsed = parseAuditEventQuery(text, value, context);
        onChange(parsed.filters);
        dispatch({ type: 'submitted', errors: parsed.errors });
    };

    const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
        switch (event.key) {
            case 'ArrowDown':
                event.preventDefault();
                dispatch({ type: 'highlight', index: open ? Math.min(active + 1, Math.max(items.length - 1, 0)) : active });
                return;
            case 'ArrowUp':
                event.preventDefault();
                dispatch({ type: 'highlight', index: Math.max(active - 1, 0) });
                return;
            case 'Enter':
                event.preventDefault();
                if (!pending && text.includes(':')) {
                    submitText();
                } else if (open && items[active]) {
                    activate(items[active]);
                } else if (!pending && text.trim()) {
                    submitText();
                }
                return;
            case 'Escape':
                dispatch({ type: pending ? 'finishField' : 'close' });
                return;
            case 'Backspace':
                if (text) {
                    return;
                }
                // An empty input steps back: out of the field being set, then into the last chip to edit it.
                if (pending) {
                    dispatch({ type: 'finishField' });
                } else if (chips.length > 0) {
                    startField(chips[chips.length - 1].field);
                }
        }
    };

    const listboxId = `${id}-suggestions`;
    const errorsId = `${id}-errors`;
    const optionId = (index: number) => `${id}-option-${index}`;

    return (
        <Box
            sx={{ position: 'relative', flex: '1 1 340px', minWidth: 0 }}
            // Presses inside the bar keep focus in the input, so only leaving the bar, by click or Tab, closes it.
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
                onClick={openBar}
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
                {chips.map(chip => (
                    <Chip
                        key={chip.field.key}
                        field={chip.field}
                        selected={chip.selected}
                        active={pendingKey === chip.field.key}
                        onEdit={() => startField(chip.field)}
                        onRemove={() => clearField(chip.field)}
                    />
                ))}
                {pending && !chips.some(chip => chip.field.key === pending.key) && <Box
                    component="span"
                    sx={{ px: 1, py: 0.25, borderRadius: 1, border: 1, borderColor: 'primary.main', fontSize: 13, display: 'inline-flex', gap: 0.5 }}
                >
                    <Box component="span" sx={{ fontWeight: 500 }}>{pending.title}</Box>
                    <Box component="span" color="text.secondary">is</Box>
                </Box>}
                <InputBase
                    inputRef={inputRef}
                    value={text}
                    onChange={event => dispatch({ type: 'type', text: event.target.value })}
                    onFocus={() => dispatch({ type: 'open' })}
                    onKeyDown={onKeyDown}
                    placeholder={pending ? `${pending.title}…` : chips.length > 0 ? '' : 'Search or filter events…'}
                    sx={{ flex: 1, minWidth: 120, fontSize: 14 }}
                    inputProps={{
                        role: 'combobox',
                        'aria-label': 'Search or filter events',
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
                            clearAll();
                        }}
                    >
                        <ClearIcon fontSize="small" />
                    </IconButton>
                </Tooltip>}
            </Box>

            {errors.length > 0 && <Typography id={errorsId} variant="caption" color="error" component="div" sx={{ mt: 0.5 }}>{errors.join(' · ')}</Typography>}

            {open && <SuggestionList
                items={items}
                active={active}
                pending={pending}
                listboxId={listboxId}
                optionId={optionId}
                empty={emptyMessage(pending, text, actorSearch.loading)}
                onHover={index => dispatch({ type: 'highlight', index })}
                onActivate={activate}
            />}
        </Box>
    );
}

export default AuditEventSearchBar;
