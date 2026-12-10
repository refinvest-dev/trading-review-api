# Book 삭제의 Normalization Run 작업공간 정리

Book 삭제 접수에서 캡처한 `RUN` 작업공간을 한 번에 하나씩 처리한다. 해당 Run에 속한 모든
Normalization attempt의 부재가 PostgreSQL에 기록된 경우에만 파일 정리를 시작한다.
기존 Core의 Run 작업공간 경로를 함께 인계받는 경우에 사용하는 준비 capability다.
[제품의 runtime 삭제 계약](https://github.com/refinvest-dev/context/blob/bb7eb41cc6dddac8c05fcd37b79935e865fbfe29/docs/TRADING_RUNTIME_DELETION.md)

| 경계 | 확인과 저장 |
| --- | --- |
| 계획 Tx | Account → Book → 삭제 요청 순으로 잠근다. 현재 lease·version·tombstone과 캡처한 Run 및 Session, owner·Book·source generation, 전체 attempt 부재를 확인한다. |
| Tx 밖 파일 정리 | 기존 Core와 같은 `SHA256("RUN:" + UUID)`로 범위를 계산한다. 먼저 `control/<key>.deleted`를 만들어 신규 workspace lease를 차단한다. 기존 공유 잠금이 해제된 후 배타 잠금 아래에서 일반 파일을 최대 128개 제거하고 Run 디렉터리의 실제 부재를 확인한다. |
| 완료 Tx | 계획의 Run과 현재 lease·version·tombstone·기한을 재검증한다. 부재를 확인했다면 해당 `RUN` 행의 `verified_at` 값과 lease 반환을 같이 커밋한다. |
| 정상 대기 | 잠금이 사용 중이거나 다음 batch가 남으면 행 증거를 기록하지 않고 5초 뒤로 재실행을 예약한다. 24시간 기한을 상한으로 사용하며 실패 횟수는 보존한다. |
| 오류와 재실행 | 파일 접근 실패는 기존 의존성 backoff로 처리한다. 불일치한 작업은 파일 정리 전에 거절한다. lease 만료나 저장 실패 뒤 다음 선점은 같은 marker와 범위를 다시 확인할 수 있다. |

Linux에서는 Java의 POSIX byte-range 잠금과 충돌하는 OFD 잠금을, Windows에서는 Java와 같은 범위의
`LockFileEx`를 사용한다. 준비에는 기존 `control`·`data`를 포함한 전용 루트의 절대 경로가 필요하다.
준비 후 디렉터리가 사라지거나 다른 디렉터리로 교체되면 부재 인정 없이 오류를 반환한다. 지원 운영체제는
Linux와 Windows다. 실제 인계에서는 기존 workspace mount의 동일성, 사용 계정 권한, 대상
파일시스템의 협력 잠금과 장애 후 복구를 검증해야 한다.
[Core workspace 경로와 잠금](https://github.com/refinvest-dev/core-api/blob/7962cf55f59f5f45248db2aeb73654c96066e7ca/tradingreview/adapter/storage/src/main/kotlin/com/refinvest/core/tradingreview/adapter/storage/LocalTradingArtifactWorkspaces.kt)

## 검증과 남은 범위

격리 PostgreSQL과 실제 임시 디렉터리로 전체 attempt 부재 전 파일 보존, 대상 Run만 정리,
해당 행만 증거 기록, 대기 후 재선점, 잘못된 작업 차단과 lease 만료·행 저장 실패 시 rollback을 확인한다.
Windows에서 별도 JDK 프로세스의 공유 `FileChannel` 잠금이 파일 삭제를 차단하고 잠금 해제 후
부재를 확인하는 로컬 검사를 실행했다. Linux 단위 테스트는 POSIX 공유 잠금과 OFD 잠금의 충돌을 검사한다.
[PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/run_copy_test.go) ·
[workspace 테스트](../internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace/run_test.go)

`TEMPORARY_COPIES`를 확정하려면 Session 업로드, raw slot, artifact, Revision 및 legacy spool과
잔여 쓰기 경로의 부재 증거가 필요하다. Analytics/Compute runtime 확인, 운영 볼륨에서의 장애 복구,
Worker Main의 스케줄링과 인계는 후속이다.
