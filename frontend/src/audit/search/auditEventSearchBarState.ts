import { SearchFieldKey } from './auditEventSearchFields';

// SearchBarState is what the search bar shows apart from the filters: whether its suggestions are open, the field
// being set and whether its operator is being chosen, the operator chosen, the text typed, the highlighted
// suggestion, and why the text last submitted couldn't be used.
export interface SearchBarState {
    open: boolean
    pendingKey: SearchFieldKey | null
    choosingOperator: boolean
    // pendingExcluded is the operator for the field being set: true for "is not". The filters hold it once the
    // field has a value.
    pendingExcluded: boolean
    text: string
    highlight: number
    errors: string[]
}

export const INITIAL_SEARCH_BAR_STATE: SearchBarState = {
    open: false, pendingKey: null, choosingOperator: false, pendingExcluded: false, text: '', highlight: 0, errors: [],
};

export type SearchBarAction =
    | { type: 'open' }
    | { type: 'close' }
    | { type: 'type', text: string }
    // startField sets a field, from its operator when chooseOperator is set or else from its values.
    | { type: 'startField', key: SearchFieldKey, excluded: boolean, chooseOperator: boolean }
    | { type: 'chooseOperator', excluded: boolean, text: string }
    | { type: 'backToOperator' }
    | { type: 'finishField' }
    | { type: 'clearText' }
    | { type: 'highlight', index: number }
    | { type: 'submitted', errors: string[] }
    | { type: 'fieldCleared', key: SearchFieldKey }
    | { type: 'allCleared' };

// The operator suggestions are "is" then "is not".
const operatorIndex = (excluded: boolean) => excluded ? 1 : 0;

// Changing the text or the field being set moves the highlight back to the top and drops the errors, which are
// about the text that was submitted.
const withInput = (state: SearchBarState, pendingKey: SearchFieldKey | null, text: string): SearchBarState =>
    ({ ...state, pendingKey, choosingOperator: pendingKey ? state.choosingOperator : false, text, highlight: 0, errors: [] });

export function searchBarReducer(state: SearchBarState, action: SearchBarAction): SearchBarState {
    switch (action.type) {
        case 'open':
            return state.open ? state : { ...state, open: true };
        case 'close':
            // Closing finishes any field being set, so the bar next opens at "Filter by". Free text stays, with
            // its errors.
            return state.pendingKey ? { ...withInput(state, null, ''), open: false } : { ...state, open: false, highlight: 0 };
        case 'type':
            return { ...withInput(state, state.pendingKey, action.text), open: true };
        case 'startField':
            return {
                ...withInput(state, action.key, ''),
                open: true,
                choosingOperator: action.chooseOperator,
                pendingExcluded: action.excluded,
                // The operator suggestions open on the field's current operator.
                highlight: action.chooseOperator ? operatorIndex(action.excluded) : 0,
            };
        case 'chooseOperator':
            return { ...withInput(state, state.pendingKey, action.text), open: true, choosingOperator: false, pendingExcluded: action.excluded };
        case 'backToOperator':
            return { ...withInput(state, state.pendingKey, ''), choosingOperator: true, highlight: operatorIndex(state.pendingExcluded) };
        case 'finishField':
            return withInput(state, null, '');
        case 'clearText':
            return withInput(state, state.pendingKey, '');
        case 'highlight':
            return { ...state, open: true, highlight: action.index };
        case 'submitted':
            return action.errors.length > 0 ? { ...state, errors: action.errors } : withInput(state, state.pendingKey, '');
        case 'fieldCleared':
            return state.pendingKey === action.key ? withInput(state, null, '') : state;
        case 'allCleared':
            return withInput(state, null, '');
    }
}
