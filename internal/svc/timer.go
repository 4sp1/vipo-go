package svc

import (
	"context"

	oapi "github.com/4sp1/vipo-go/internal/port/oapi"
)

func (s *Service) GetTimerState(ctx context.Context, _ oapi.GetTimerStateRequestObject) (oapi.GetTimerStateResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) StartTimer(ctx context.Context, req oapi.StartTimerRequestObject) (oapi.StartTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) PauseTimer(ctx context.Context, _ oapi.PauseTimerRequestObject) (oapi.PauseTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) ResumeTimer(ctx context.Context, _ oapi.ResumeTimerRequestObject) (oapi.ResumeTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) StopTimer(ctx context.Context, _ oapi.StopTimerRequestObject) (oapi.StopTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) CancelTimer(ctx context.Context, _ oapi.CancelTimerRequestObject) (oapi.CancelTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}
