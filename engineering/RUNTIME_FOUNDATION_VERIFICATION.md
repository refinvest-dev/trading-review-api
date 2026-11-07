# API/Worker 실행 기반 검증 기록

대상은 [실행 기반 설계](../docs/architecture/16-runtime-foundation.md)와 실제 platform Runner다.
제품 API·Compute 연동·migration·서비스 E2E 완료를 주장하지 않는다.

## 변경과 검사

- `cmd/api`, `cmd/worker` build, 명시 환경 config, JSON logging, 초기 DB 연결/Ping을 추가했다.
- API의 실제 HTTP `/livez`·`/readyz`, 실제 DB Tx, process Context 취소 후 pool 종료를 검사한다.
- DB pool 종료 뒤 readiness 503, Worker standby의 live 200/ready 503, 설정·시작 로그의 credential
  비노출을 검사한다.
- graceful drain에서 수락한 요청 대기, 강제 connection Close 뒤 협조적 handler join,
  취소를 무시한 handler의 `ErrUndrained`를 실제 TCP/HTTP로 검사한다.
- production Runner의 기본 isolation override·read-only session 거절·필수 cleanup observer 설정과
  보수적 commit 분류를 검사한다. private commit fault hook은 production에 두지 않는다.
- 기존 Tx/Guard/queue/실제 TCP fault/DB retry 실험이 같은 production Runner를 소비한다.
  두 synthetic commit-hook 검사는 제거하고 40003 순수 분류 검사를 추가했다.
- production 직접 import 검사와 금지 import의 검출 예시를 추가했다. 전체 미래 업무 graph 증명은 아니다.

## 재현 명령

Go 1.27.3, PostgreSQL 17, loopback `refinvest_integration`을 사용한다. private 환경에서 테스트 URL을
주입하고 `TRADING_REVIEW_REQUIRE_DB=1`로 DB 미설정을 실패 처리한다.

```sh
gofmt -l cmd internal experiments
go build ./cmd/...
go vet ./...
go test -race -count=1 -timeout=3m ./...
```

CI는 module tidy drift도 검사한다. fixture는 실행별 `tr_tx_<24 hex>` schema만 생성/정리한다.
runtime DB URL 환경을 테스트 URL의 대체값으로 사용하지 않는다. 기존 서비스 data/schema/history와
다른 backend를 초기화하거나 중단하지 않는다.

## 실행 결과

로컬 Windows에서 format/build/vet는 통과했다. `CGO_ENABLED=0 go test -count=1 -timeout=3m -json ./...`은
TCP listener/connect 생성 중 Windows의 `invalid pointer address` 오류로 실패했다. package 병렬도를
`-p=1`로 제한한 실행도 실패했다. 이 실행에서는 기존 DB/transport/Guard/queue와 신규 bootstrap,
database/config/import 검사는 통과했으나 HTTP drain의 3개 검사가 listener 생성에서 실패했다.
HTTP package 단독 실행도 첫 검사는 통과하고 나머지 두 검사가 같은 listener 오류로 실패했다.
원인을 특정하지 않았으며 재시도/skip으로 성공 처리하지 않았다.

Windows race는 선행 실험부터 loader `0xc0000139` 제약이 있어 이번 로컬 실행을 race 성공으로
표시하지 않는다. Linux PostgreSQL/race 결과는 이 변경의 PR Actions에서 별도로 확인한다.

## 해석과 남은 검증

이 검사는 실제 socket·DB·driver 경로와 단위 검사를 구분한다. 자동 검사는 프로세스 Context 취소를
통해 drain을 검증하며 OS가 실제 binary에 SIGTERM을 전달하는 배포 리허설은 아직 하지 않았다.
runtime readiness는 기술 DB 상태만 확인한다. 인증/업무 schema·장기 Run deadline·durable job 취소,
Core/Gateway wire·Compute/Storage/ACK, UNKNOWN의 제품 멱등성 복구는 아직 구현하지 않았다.
TLS/proxy·DB/OS crash·storage/replication 장애·서비스 E2E도 후속 검증이다.

이전 [Tx 장애 보고서](TRANSACTION_RECOVERY_SPIKE.md)의 80 pass event는 그 변경 당시 결과다.
현재 fixture가 production Runner를 소비하고 synthetic seam 두 개를 제거했으므로 동일 개수로
보고하지 않는다. 기존 보고서의 historical 결과와 현재 CI를 구분한다.
