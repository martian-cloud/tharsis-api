// SearchBarState is what the search bar shows apart from the filters: whether its suggestions are open, the field
// being set and whether its operator is being chosen, the operator chosen, the text typed, the highlighted
// suggestion, and why the text last submitted couldn't be used.
export interface SearchBarState {
    open: boolean
    pendingKey: string | null
    choosingOperator: boolean
    // pendingOperator is the operator for the field being set, such as "is not". The filters hold it once the field
    // has a value.
    pendingOperator: string
    text: string
    highlight: number
    errors: string[]
}

export const INITIAL_SEARCH_BAR_STATE: SearchBarState = {
    open: false, pendingKey: null, choosingOperator: false, pendingOperator: '', text: '', highlight: 0, errors: [],
};

export type SearchBarAction =
    | { type: 'open' }
    | { type: 'close' }
    // applied is a value set that leaves nothing more to choose: the field is done, the text cleared, the menu closed.
    | { type: 'applied' }
    | { type: 'type', text: string }
    // startField sets a field, from its operator when chooseOperator is set or else from its values, which text may
    // start as. operatorIndex is where the operator is in the field's list, which opens on it.
    | { type: 'startField', key: string, operator: string, operatorIndex: number, chooseOperator: boolean, text?: string }
    | { type: 'chooseOperator', operator: string, text: string }
    | { type: 'backToOperator', operatorIndex: number }
    | { type: 'finishField' }
    | { type: 'clearText' }
    | { type: 'highlight', index: number }
    | { type: 'submitted', errors: string[] }
    | { type: 'fieldCleared', key: string }
    | { type: 'allCleared' };

// Changing the text or the field being set moves the highlight back to the top and drops the errors, which are
// about the text that was submitted.
const withInput = (state: SearchBarState, pendingKey: string | null, text: string): SearchBarState =>
    ({ ...state, pendingKey, choosingOperator: pendingKey ? state.choosingOperator : false, text, highlight: 0, errors: [] });

export function searchBarReducer(state: SearchBarState, action: SearchBarAction): SearchBarState {
    switch (action.type) {
        case 'open':
            return state.open ? state : { ...state, open: true };
        case 'close':
            // Closing finishes any field being set, so the bar next opens at "Filter by". Free text stays, with
            // its errors.
            return state.pendingKey ? { ...withInput(state, null, ''), open: false } : { ...state, open: false, highlight: 0 };
        case 'applied':
            return { ...withInput(state, null, ''), open: false };
        case 'type':
            return { ...withInput(state, state.pendingKey, action.text), open: true };
        case 'startField':
            return {
                ...withInput(state, action.key, action.text ?? ''),
                open: true,
                choosingOperator: action.chooseOperator,
                pendingOperator: action.operator,
                highlight: action.chooseOperator ? action.operatorIndex : 0,
            };
        case 'chooseOperator':
            return { ...withInput(state, state.pendingKey, action.text), open: true, choosingOperator: false, pendingOperator: action.operator };
        case 'backToOperator':
            return { ...withInput(state, state.pendingKey, ''), choosingOperator: true, highlight: action.operatorIndex };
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
