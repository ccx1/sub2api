package service

import (
	"context"
	"errors"
	"net/http"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type vm2apiDeleteRepoStub struct {
	VM2APIRepository
	id  string
	err error
}

func (r *vm2apiDeleteRepoStub) DeleteConnection(_ context.Context, id string) error {
	r.id = id
	return r.err
}

func TestVM2APIDeleteConnectionValidatesIDAndRepository(t *testing.T) {
	repo := &vm2apiDeleteRepoStub{}
	s := NewVM2APIService(repo, nil)
	err := s.DeleteConnection(context.Background(), " \t")
	status, _ := infraerrors.ToHTTP(err)
	require.Equal(t, http.StatusBadRequest, status)
	require.Empty(t, repo.id)

	var unavailable *VM2APIService
	err = unavailable.DeleteConnection(context.Background(), "conn")
	status, _ = infraerrors.ToHTTP(err)
	require.Equal(t, http.StatusServiceUnavailable, status)
	err = NewVM2APIService(&vm2apiMemoryRepo{}, nil).DeleteConnection(context.Background(), "conn")
	status, _ = infraerrors.ToHTTP(err)
	require.Equal(t, http.StatusServiceUnavailable, status)
}

func TestVM2APIDeleteConnectionForwardsAtomicRepositoryResult(t *testing.T) {
	for _, expected := range []error{nil, ErrVM2APIConnectionNotFound, ErrVM2APIConnectionInUse, errors.New("storage unavailable")} {
		repo := &vm2apiDeleteRepoStub{err: expected}
		err := NewVM2APIService(repo, nil).DeleteConnection(context.Background(), " conn ")
		require.Equal(t, "conn", repo.id)
		if expected == nil {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, expected)
		}
	}
}
