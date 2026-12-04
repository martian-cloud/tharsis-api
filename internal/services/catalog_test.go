package services

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/run"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func TestFetchModel(t *testing.T) {
	sampleRun := &models.Run{Metadata: models.ResourceMetadata{ID: uuid.NewString()}}
	runGID := gid.ToGlobalID(types.RunModelType, sampleRun.Metadata.ID)
	runTRN := trn.TypeRun.Build(runGID)

	type testCase struct {
		name            string
		searchValue     string
		anonymous       bool
		dbRun           *models.Run
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{name: "fetch by TRN", searchValue: runTRN, dbRun: sampleRun},
		{name: "fetch by GID", searchValue: runGID},
		{name: "TRN not found", searchValue: runTRN, expectErrorCode: errors.ENotFound},
		{name: "anonymous caller can't resolve a TRN", searchValue: runTRN, anonymous: true, dbRun: sampleRun, expectErrorCode: errors.EUnauthorized},
		{name: "TRN resource type not supported", searchValue: "trn:invalid:some/path", expectErrorCode: errors.EInvalid},
		{name: "gid code not supported", searchValue: gid.ToGlobalID(types.ModelType{}, uuid.NewString()), expectErrorCode: errors.EInvalid},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			// We use just one service for testing since logic for all others is the same
			mockRunService := run.NewMockService(t)
			mockRuns := db.NewMockRuns(t)

			if trn.IsTRN(test.searchValue) && trn.MustParseAny(test.searchValue).Type().String() == types.RunModelType.Name() && !test.anonymous {
				mockRuns.On("GetRunByTRN", mock.Anything, test.searchValue).Return(test.dbRun, nil)
			}

			// The service is only reached when the TRN resolves or a GID is used
			if test.expectErrorCode == "" {
				mockRunService.On("GetRunByID", mock.Anything, sampleRun.Metadata.ID).Return(sampleRun, nil)
			}

			catalog := &Catalog{RunService: mockRunService}
			catalog.Init(&db.Client{Runs: mockRuns})

			ctx := t.Context()
			if !test.anonymous {
				caller := auth.NewMockCaller(t)
				if test.expectErrorCode == errors.ENotFound {
					caller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound)))
				}
				ctx = auth.WithCaller(ctx, caller)
			}

			actualModel, err := catalog.FetchModel(ctx, test.searchValue)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.IsType(t, &models.Run{}, actualModel)
			assert.Equal(t, sampleRun.Metadata.ID, actualModel.GetID())
		})
	}
}

func TestFetchModelID(t *testing.T) {
	sampleRun := &models.Run{Metadata: models.ResourceMetadata{ID: uuid.NewString()}}
	runGID := gid.ToGlobalID(types.RunModelType, sampleRun.Metadata.ID)
	runTRN := trn.TypeRun.Build(runGID)

	testCases := []struct {
		name            string
		searchValue     string
		anonymous       bool
		dbRun           *models.Run
		expectErrorCode errors.CodeType
	}{
		{name: "fetch by TRN", searchValue: runTRN, dbRun: sampleRun},
		{name: "fetch by GID", searchValue: runGID},
		{name: "TRN not found", searchValue: runTRN, expectErrorCode: errors.ENotFound},
		{name: "anonymous caller can't resolve a TRN", searchValue: runTRN, anonymous: true, dbRun: sampleRun, expectErrorCode: errors.EUnauthorized},
		{name: "TRN resource type not supported", searchValue: "trn:invalid:some/path", expectErrorCode: errors.EInvalid},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			// No service calls are expected: the ID is returned without a permission check
			mockRuns := db.NewMockRuns(t)

			if trn.IsTRN(test.searchValue) && trn.MustParseAny(test.searchValue).Type().String() == types.RunModelType.Name() && !test.anonymous {
				mockRuns.On("GetRunByTRN", mock.Anything, test.searchValue).Return(test.dbRun, nil)
			}

			catalog := &Catalog{RunService: run.NewMockService(t)}
			catalog.Init(&db.Client{Runs: mockRuns})

			ctx := t.Context()
			if !test.anonymous {
				caller := auth.NewMockCaller(t)
				if test.expectErrorCode == errors.ENotFound {
					caller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound)))
				}
				ctx = auth.WithCaller(ctx, caller)
			}

			actualID, err := catalog.FetchModelID(ctx, test.searchValue)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, sampleRun.Metadata.ID, actualID)
		})
	}
}

func Test_Init(t *testing.T) {
	// We use just one service for testing since logic for all others is the same
	mockRunService := run.NewMockService(t)

	catalog := &Catalog{
		RunService: mockRunService,
	}

	catalog.Init(nil)

	require.NotEmpty(t, catalog.gidFetchers)
	require.NotEmpty(t, catalog.trnFetchers)
}

func Test_addFetchers(t *testing.T) {
	mockRunService := run.NewMockService(t)

	catalog := &Catalog{
		RunService: mockRunService,
	}

	catalog.addModelFetchers(types.RunModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return mockRunService.GetRunByNodeID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return mockRunService.GetRunByTRN(ctx, value)
		},
	)

	require.NotEmpty(t, catalog.gidFetchers)
	require.NotEmpty(t, catalog.trnFetchers)
}

func Test_getModelFetcherByTRNType(t *testing.T) {
	mockRunService := run.NewMockService(t)

	catalog := &Catalog{}

	catalog.addModelFetchers(types.RunModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return mockRunService.GetRunByNodeID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return mockRunService.GetRunByTRN(ctx, value)
		},
	)

	// By ResourceType
	actualFetchMethods, ok := catalog.getModelFetcherByTRNType(types.RunModelType.TRNType())
	require.True(t, ok)
	require.NotNil(t, actualFetchMethods)
}

func Test_getModelFetcherByGIDCode(t *testing.T) {
	mockRunService := run.NewMockService(t)

	catalog := &Catalog{
		RunService: mockRunService,
	}

	catalog.addModelFetchers(types.RunModelType,
		func(ctx context.Context, value string) (models.Model, error) {
			return mockRunService.GetRunByNodeID(ctx, value)
		},
		func(ctx context.Context, value string) (models.Model, error) {
			return mockRunService.GetRunByTRN(ctx, value)
		},
	)

	// By GID
	actualFetchMethods, ok := catalog.getModelFetcherByGIDCode(types.RunModelType.GIDCode())
	require.True(t, ok)
	require.NotNil(t, actualFetchMethods)
}
