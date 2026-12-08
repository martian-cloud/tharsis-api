import CheckIcon from '@mui/icons-material/Check';
import ClearIcon from '@mui/icons-material/Clear';
import CloseIcon from '@mui/icons-material/Close';
import SearchIcon from '@mui/icons-material/Search';
import { Box, ButtonBase, IconButton, InputBase, Paper, SxProps, Theme, Tooltip, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { Fragment, KeyboardEvent, MouseEvent, ReactNode, useEffect, useId, useMemo, useReducer, useRef, useState } from 'react';
import { useRelayEnvironment } from 'react-relay/hooks';
import { fetchQuery, Subscription } from 'relay-runtime';
import { AuditEventFilterState } from './AuditEventFilters';
import { parseAuditEventQuery } from './auditEventQuery';
import { canHideCommonEvents, commonEventsHidden, setCommonEventsHidden } from './commonEvents';
import { INITIAL_SEARCH_BAR_STATE, searchBarReducer } from './auditEventSearchBarState';
import {
    applyTerm, availableFields, chipText, fieldByKey, isExcluded, matchingActions, matchingOptions, operatorText, SearchContext,
    SearchField, SearchOption, setExcluded,
} from './auditEventSearchFields';
import { AuditEventSearchBarActorsQuery } from './__generated__/AuditEventSearchBarActorsQuery.graphql';
import { AuditEventSearchBarNamespacesQuery } from './__generated__/AuditEventSearchBarNamespacesQuery.graphql';

const HIDE_COMMON_LABEL = 'Hide common events';

// sectionOf is the heading an item is listed under: quick filters have their own, at the top, and the rest go under
// the list's heading.
const sectionOf = (item: Item, heading: string) => item.kind === 'hideCommon' ? 'Quick filters' : heading;

// The number of actions offered while typing before a field is chosen.
const ACTIONS_SUGGESTED = 5;
// How long the actor and namespace searches wait after typing stops.
const SEARCH_DELAY_MS = 300;

interface Props {
    value: AuditEventFilterState
    onChange: (value: AuditEventFilterState) => void
    // actorGroupPath is the group whose service accounts the actor search finds; null searches users only.
    actorGroupPath: string | null
    // context is what the bar offers: the fields, and the values of its list fields.
    context: SearchContext
    // linkErrors say why filters in the URL weren't used. They show unless typed text has errors of its own.
    linkErrors: string[]
}

// Item is one row of the suggestions: a field to filter by, a quick filter, an operator or a value of the field being
// set, the text as typed for a free-form field, every action matching the text, or one action to filter by straight
// away. Text typed with a leading - offers the fields and actions to exclude.
type Item =
    | { kind: 'field', field: SearchField, excluded: boolean }
    // The quick filter hides common events; it is checked while they're hidden, and toggles them.
    | { kind: 'hideCommon', checked: boolean }
    | { kind: 'operator', field: SearchField, excluded: boolean, checked: boolean }
    | { kind: 'value', field: SearchField, option: SearchOption, checked: boolean }
    | { kind: 'freeForm', field: SearchField, text: string }
    | { kind: 'allActions', text: string, options: SearchOption[], excluded: boolean }
    | { kind: 'action', option: SearchOption, excluded: boolean };

const itemKey = (item: Item) => {
    switch (item.kind) {
        case 'field': return `field:${item.field.key}`;
        case 'hideCommon': return 'hideCommon';
        case 'operator': return `operator:${item.excluded}`;
        case 'value': return `value:${item.option.value}`;
        case 'freeForm': return 'freeForm';
        case 'allActions': return 'allActions';
        case 'action': return `action:${item.option.value}`;
    }
};

const itemLabel = (item: Item) => {
    switch (item.kind) {
        case 'field': return item.excluded ? `${item.field.title} is not` : item.field.title;
        case 'hideCommon': return HIDE_COMMON_LABEL;
        case 'operator': return operatorText(item.excluded, false);
        case 'freeForm': return `Use “${item.text}”`;
        case 'allActions': return `${item.excluded ? 'Exclude all' : 'All'} actions matching “${item.text}”`;
        case 'action': return item.excluded ? `Exclude ${item.option.label}` : item.option.label;
        case 'value': return item.option.label;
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
        }, SEARCH_DELAY_MS);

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

// useNamespaceSearch searches groups and workspaces whose paths match text, once typing stops. Empty text lists the
// first ones, so the field offers some as soon as it's chosen; null text searches nothing.
function useNamespaceSearch(text: string | null) {
    const environment = useRelayEnvironment();
    const [result, setResult] = useState<{ search: string | null, options: SearchOption[] }>({ search: null, options: [] });
    const search = text === null ? null : text.trim();

    useEffect(() => {
        if (search === null) {
            return;
        }

        let subscription: Subscription | undefined;
        const timer = setTimeout(() => {
            subscription = fetchQuery<AuditEventSearchBarNamespacesQuery>(environment, graphql`
                query AuditEventSearchBarNamespacesQuery($search: String!) {
                    namespaces(first: 50, search: $search, sort: FULL_PATH_ASC) {
                        edges {
                            node {
                                __typename
                                id
                                fullPath
                            }
                        }
                    }
                }
            `, { search }, { fetchPolicy: 'network-only' })
                .subscribe({
                    next: response => setResult({
                        search,
                        options: response.namespaces.edges?.flatMap(edge => edge?.node
                            ? [{ value: edge.node.fullPath, label: edge.node.fullPath, description: edge.node.__typename === 'Workspace' ? 'workspace' : 'group' }]
                            : []) ?? [],
                    }),
                    error: () => setResult({ search, options: [] }),
                });
        }, SEARCH_DELAY_MS);

        return () => {
            clearTimeout(timer);
            subscription?.unsubscribe();
        };
    }, [search, environment]);

    const current = result.search === search;
    return { options: current ? result.options : [], loading: search !== null && !current };
}

// emptyMessage says why there are no suggestions, and what to type instead.
function emptyMessage(pending: SearchField | null, text: string, searchLoading: boolean): string {
    const typed = text.trim();
    if (!pending) {
        return typed.includes(':') ? 'Press Enter to apply' : 'No fields or actions match';
    }
    switch (pending.suggestions) {
        case 'actorSearch':
            if (!typed) {
                return 'Type to search users and service accounts, or paste a global ID or TRN';
            }
            return pending.noMatchReason?.(typed) ?? (searchLoading ? 'Searching…' : 'No users or service accounts match');
        case 'namespaceSearch':
            return searchLoading ? 'Searching…' : 'No groups or workspaces match';
        case 'freeForm':
            return (typed && pending.validate?.(typed)) || `Type ${pending.freeFormHint} and press Enter`;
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
        { display: 'inline-flex', alignItems: 'center', px: 1, py: 0.5, minWidth: 0, fontSize: 'inherit', whiteSpace: 'nowrap' },
        ...(Array.isArray(sx) ? sx : [sx]),
    ];
    return onClick
        ? <ButtonBase onClick={onClick} aria-label={label} sx={styles}>{children}</ButtonBase>
        : <Box component="span" sx={styles}>{children}</Box>;
}

// Chip shows a field's filter as separate segments: its field, its operator and its values, each of which can be
// clicked to edit it. Without values it is the field being set, with its operator once chosen.
function Chip({ field, selected, excluded, showOperator = true, active, onEdit, onRemove }: {
    field: SearchField
    selected: SearchOption[]
    excluded: boolean
    showOperator?: boolean
    active: boolean
    onEdit?: (part: ChipPart) => void
    onRemove?: () => void
}) {
    const text = chipText(field, selected, excluded);
    const edit = (part: ChipPart) => onEdit && ((event: MouseEvent<HTMLElement>) => {
        event.stopPropagation();
        onEdit(part);
    });
    return (
        <Box
            component="span"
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
            {showOperator && <Segment
                label={field.excludable ? `Change operator ${text.operator}` : `Edit filter ${text.title}`}
                onClick={edit(field.excludable ? 'operator' : 'values')}
                // "is not" reads stronger, so a chip that leaves events out stands apart.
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

function SuggestionList({ items, active, pending, heading, multiselect, listboxId, optionId, empty, onHover, onActivate }: {
    items: Item[]
    active: number
    pending: SearchField | null
    heading: string
    multiselect: boolean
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
            {items.length === 0 && <Typography variant="overline" color="textSecondary" component="div" sx={{ px: 1.5, pt: 1, lineHeight: 1.5 }}>
                {heading}
            </Typography>}
            <Box component="ul" role="listbox" id={listboxId} aria-multiselectable={multiselect} sx={{ listStyle: 'none', m: 0, p: 0.5 }}>
                {items.map((item, index) => {
                    const description = itemDescription(item);
                    const section = sectionOf(item, heading);
                    const startsSection = index === 0 || sectionOf(items[index - 1], heading) !== section;
                    return (
                        <Fragment key={itemKey(item)}>
                            {startsSection && <Typography
                                component="li"
                                role="presentation"
                                variant="overline"
                                color="textSecondary"
                                sx={{ px: 1, pt: index === 0 ? 0.5 : 1, mt: index === 0 ? 0 : 0.5, lineHeight: 1.5, borderTop: index === 0 ? 0 : 1, borderColor: 'divider' }}
                            >
                                {section}
                            </Typography>}
                            <Box
                                component="li"
                                id={optionId(index)}
                                role="option"
                                aria-selected={'checked' in item ? item.checked : index === active}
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
                                {/* Values and operators keep a column for the check; the quick filter shows it on the right,
                                    so its label lines up with the fields below it. */}
                                {'checked' in item && item.kind !== 'hideCommon' && <CheckIcon sx={{ fontSize: 16, visibility: item.checked ? 'visible' : 'hidden', color: 'primary.main' }} />}
                                <Typography variant="body2" sx={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                    {itemLabel(item)}
                                </Typography>
                                {description && <Typography variant="caption" color="textSecondary" sx={{ ml: 'auto', flexShrink: 0, fontFamily: pending?.key === 'action' ? 'monospace' : undefined }}>{description}</Typography>}
                                {item.kind === 'hideCommon' && item.checked && <CheckIcon sx={{ ml: 'auto', fontSize: 16, color: 'primary.main' }} />}
                            </Box>
                        </Fragment>
                    );
                })}
            </Box>
            {items.length === 0 && <Typography variant="body2" color="textSecondary" sx={{ px: 1.5, pb: 1.25 }}>{empty}</Typography>}
            {!pending && <Typography variant="caption" color="textSecondary" component="div" sx={{ px: 1.5, py: 1, borderTop: 1, borderColor: 'divider' }}>
                Or type key:value terms such as result:denied, or -type:job to exclude, and press Enter.
            </Typography>}
            {multiselect && <Typography variant="caption" color="textSecondary" component="div" sx={{ px: 1.5, py: 1, borderTop: 1, borderColor: 'divider' }}>
                Choose any number of values. Press Backspace or Escape when done.
            </Typography>}
        </Paper>
    );
}

// AuditEventSearchBar filters audit events from one input, as tokens: choose a field, its operator ("is" or "is
// not") where it can exclude, then its values, and each field becomes a chip such as "Result is one of failure,
// denied". Values within a field are ORed and the fields are ANDed. It is the view's only filter control besides the
// time range. Typed key:value text such as "result:denied" or "-type:job" is applied on Enter.
function AuditEventSearchBar({ value, onChange, actorGroupPath, context, linkErrors }: Props) {
    const { catalogActions } = context;
    const fields = useMemo(() => availableFields(context), [context]);

    const [state, dispatch] = useReducer(searchBarReducer, INITIAL_SEARCH_BAR_STATE);
    const { open, pendingKey, choosingOperator, text } = state;
    const errors = state.errors.length > 0 ? state.errors : linkErrors;
    const inputRef = useRef<HTMLInputElement>(null);
    // Set by the arrow keys, so only keyboard moves scroll the list; scrolling on hover would move it under the
    // pointer.
    const scrollToActive = useRef(false);
    const id = useId();

    const pending = pendingKey ? fieldByKey(pendingKey) : null;
    // Text the actor search can't match, such as a UUID, isn't sent to it.
    const actorSearchable = pending?.suggestions === 'actorSearch' && !pending.noMatchReason?.(text.trim());
    const actorSearch = useActorSearch(actorSearchable ? text : null, actorGroupPath);
    const namespaceSearch = useNamespaceSearch(pending?.suggestions === 'namespaceSearch' ? text : null);

    const chips = fields
        .map(field => ({ field, selected: field.selected(value, context), excluded: isExcluded(value, field) }))
        .filter(chip => chip.selected.length > 0);
    const pendingChip = chips.find(chip => chip.field.key === pendingKey);
    // The field being set takes its operator from its chip, or from the bar until it has a value.
    const pendingExcluded = pendingChip ? pendingChip.excluded : state.pendingExcluded;

    const items: Item[] = useMemo(() => {
        const typed = text.trim();
        if (!pending) {
            const excluded = typed.startsWith('-');
            const search = excluded ? typed.slice(1) : typed;
            const needle = search.toLowerCase();
            const matchingFields: Item[] = fields
                .filter(field => (field.excludable || !excluded) && field.title.toLowerCase().includes(needle))
                .map(field => ({ kind: 'field', field, excluded }));
            // The quick filter is offered while the action filter can take it, or to show the events it hid.
            const hidden = commonEventsHidden(value, context);
            const quickFilters: Item[] = !excluded && (hidden || canHideCommonEvents(value, context)) && HIDE_COMMON_LABEL.toLowerCase().includes(needle)
                ? [{ kind: 'hideCommon', checked: hidden }]
                : [];
            if (needle.length < 2 || needle.includes(':')) {
                return [...quickFilters, ...matchingFields];
            }
            const actions = matchingActions(catalogActions, needle);
            const allActions: Item[] = actions.length > 1 ? [{ kind: 'allActions', text: search, options: actions, excluded }] : [];
            return [...quickFilters, ...matchingFields, ...allActions, ...actions.slice(0, ACTIONS_SUGGESTED).map(option => ({ kind: 'action' as const, option, excluded }))];
        }

        if (choosingOperator) {
            return [false, true].map(excluded => ({ kind: 'operator', field: pending, excluded, checked: excluded === pendingExcluded }));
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
            case 'namespaceSearch':
                return namespaceSearch.options.map(valueItem);
            default:
                return typedItems;
        }
    }, [pending, choosingOperator, pendingExcluded, text, fields, catalogActions, value, context, actorSearch.options, namespaceSearch.options]);

    // Search results can arrive after the highlight moved, so it is clamped to what the list now holds.
    const active = Math.max(Math.min(state.highlight, items.length - 1), 0);

    useEffect(() => {
        if (scrollToActive.current) {
            scrollToActive.current = false;
            document.getElementById(`${id}-option-${active}`)?.scrollIntoView({ block: 'nearest' });
        }
    }, [active, id]);

    const focus = () => inputRef.current?.focus();

    const openBar = () => {
        dispatch({ type: 'open' });
        focus();
    };

    // startField sets a field: from its operator where it can exclude, unless only its values are being edited.
    const startField = (field: SearchField, fromValues = false) => {
        dispatch({ type: 'startField', key: field.key, excluded: isExcluded(value, field), chooseOperator: field.excludable && !fromValues });
        focus();
    };

    // chooseOperator sets the operator of the field being set, which changes its chip's straight away.
    const chooseOperator = (excluded: boolean, typed = '') => {
        if (pending) {
            onChange(setExcluded(value, pending, excluded, context));
        }
        dispatch({ type: 'chooseOperator', excluded, text: typed });
    };

    // addActions applies actions picked from the suggestions as typed terms are.
    const addActions = (options: SearchOption[], excluded: boolean) => {
        const action = fieldByKey('action');
        const errors: string[] = [];
        const next = options.reduce((filters, option) => {
            const applied = applyTerm(filters, action, option, excluded, context);
            if ('error' in applied) {
                errors.push(applied.error);
                return filters;
            }
            return applied.filters;
        }, value);
        onChange(next);
        dispatch(errors.length > 0 ? { type: 'submitted', errors } : { type: 'clearText' });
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
                if (item.excluded) {
                    // Typed with a leading -, so the operator is already chosen.
                    onChange(setExcluded(value, item.field, true, context));
                    dispatch({ type: 'startField', key: item.field.key, excluded: true, chooseOperator: false });
                } else {
                    startField(item.field);
                }
                return;
            case 'operator':
                chooseOperator(item.excluded);
                return;
            case 'hideCommon':
                onChange(setCommonEventsHidden(value, !item.checked, context));
                dispatch({ type: 'clearText' });
                return;
            case 'action':
                addActions([item.option], item.excluded);
                return;
            case 'allActions':
                addActions(item.options, item.excluded);
                return;
            case 'freeForm':
                // Free-form fields take one value, so the menu closes once it's set.
                onChange(setExcluded(item.field.add(value, { value: item.text, label: item.text }), item.field, pendingExcluded, context));
                dispatch({ type: 'close' });
                return;
            case 'value': {
                const next = item.checked && item.field.multiple ? item.field.remove(value, item.option) : item.field.add(value, item.option);
                onChange(setExcluded(next, item.field, pendingExcluded, context));
                // A field with several values stays open for the next; one with a single value closes the menu.
                dispatch({ type: item.field.multiple ? 'clearText' : 'close' });
            }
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
                scrollToActive.current = true;
                dispatch({ type: 'highlight', index: open ? Math.min(active + 1, Math.max(items.length - 1, 0)) : active });
                return;
            case 'ArrowUp':
                event.preventDefault();
                scrollToActive.current = true;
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
                // An empty input steps back a segment at a time: from the values to the operator, out of the field
                // being set, then into the last chip's values.
                if (pending && !choosingOperator && pending.excludable) {
                    dispatch({ type: 'backToOperator' });
                } else if (pending) {
                    dispatch({ type: 'finishField' });
                } else if (chips.length > 0) {
                    startField(chips[chips.length - 1].field, true);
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
                        excluded={chip.excluded}
                        active={pendingKey === chip.field.key}
                        onEdit={part => startField(chip.field, part === 'values')}
                        onRemove={() => clearField(chip.field)}
                    />
                ))}
                {pending && !pendingChip && <Chip
                    field={pending}
                    selected={[]}
                    excluded={pendingExcluded}
                    showOperator={!choosingOperator}
                    active
                />}
                <InputBase
                    inputRef={inputRef}
                    value={text}
                    onChange={event => {
                        const typed = event.target.value;
                        if (!choosingOperator) {
                            dispatch({ type: 'type', text: typed });
                        } else if (typed === '-' || typed === '!') {
                            chooseOperator(true);
                        } else {
                            // Typing a value takes the highlighted operator.
                            chooseOperator(active === 1, typed);
                        }
                    }}
                    onFocus={() => dispatch({ type: 'open' })}
                    onKeyDown={onKeyDown}
                    placeholder={pending ? (choosingOperator ? 'Operator…' : 'Value…') : chips.length > 0 ? '' : 'Search or filter events…'}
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
                heading={!pending ? 'Filter by' : choosingOperator ? pending.title : `${pending.title} ${operatorText(pendingExcluded, pending.multiple)}`}
                multiselect={!!pending?.multiple && !choosingOperator}
                listboxId={listboxId}
                optionId={optionId}
                empty={emptyMessage(pending, text, actorSearch.loading || namespaceSearch.loading)}
                onHover={index => {
                    scrollToActive.current = false;
                    dispatch({ type: 'highlight', index });
                }}
                onActivate={activate}
            />}
        </Box>
    );
}

export default AuditEventSearchBar;
