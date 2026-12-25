package com.ajay.friday.data

import androidx.room.Dao
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query
import androidx.room.Transaction
import kotlinx.coroutines.flow.Flow

@Dao
interface OutboxDao {
    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun insertIfAbsent(item: OutboxMessageEntity): Long

    @Query("SELECT * FROM outbox_messages WHERE stage IN ('LOCAL_DRAFT', 'QUEUED_LOCAL') ORDER BY createdUtc ASC")
    suspend fun getPendingToSend(): List<OutboxMessageEntity>

    @Query("SELECT * FROM outbox_messages ORDER BY createdUtc ASC")
    fun observeAll(): Flow<List<OutboxMessageEntity>>

    @Query("SELECT * FROM outbox_messages ORDER BY createdUtc ASC")
    suspend fun listAllOnce(): List<OutboxMessageEntity>

    @Query("UPDATE outbox_messages SET stage = :stage, serverMessageId = :serverMsgId, serverSeq = :seq, lastError = NULL, updatedUtc = :updatedUtc WHERE clientId = :clientId")
    suspend fun markAccepted(clientId: String, stage: String, serverMsgId: String, seq: Long, updatedUtc: Long)

    @Query("UPDATE outbox_messages SET attempts = attempts + 1, lastError = :error, updatedUtc = :updatedUtc WHERE clientId = :clientId")
    suspend fun recordAttemptFailure(clientId: String, error: String, updatedUtc: Long)

    @Query("UPDATE outbox_messages SET stage = 'FINAL_FAILED', lastError = :error, updatedUtc = :updatedUtc WHERE clientId = :clientId")
    suspend fun markFailed(clientId: String, error: String, updatedUtc: Long)

    @Query("DELETE FROM outbox_messages WHERE stage IN ('LOCAL_DRAFT', 'QUEUED_LOCAL', 'FINAL_FAILED')")
    suspend fun clearPendingAndFailed()

    @Query("DELETE FROM outbox_messages")
    suspend fun clearAll()
}

@Dao
interface MessageDao {
    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsertAll(items: List<MessageEntity>)

    @Query("SELECT * FROM messages WHERE threadId = :threadId AND deletedUtc IS NULL ORDER BY seq ASC, createdUtc ASC")
    fun observeThreadMessages(threadId: String): Flow<List<MessageEntity>>

    @Query("SELECT * FROM messages WHERE deletedUtc IS NULL ORDER BY seq ASC, createdUtc ASC")
    suspend fun listActiveOnce(): List<MessageEntity>

    @Query("SELECT * FROM messages WHERE messageId = :messageId LIMIT 1")
    suspend fun findById(messageId: String): MessageEntity?

    @Query("UPDATE messages SET body = '', deletedUtc = :deletedUtc, seq = :seq, conflictNote = :conflictNote WHERE messageId = :messageId")
    suspend fun markTombstoned(messageId: String, deletedUtc: Long, seq: Long, conflictNote: String?)

    @Query("DELETE FROM messages WHERE clientId LIKE 'welcome-%' AND messageId != 'MSG-WELCOME-ONCE'")
    suspend fun deleteLegacyDuplicateWelcomeMessages()

    @Query("DELETE FROM messages WHERE clientId = :clientId AND messageId LIKE 'LOCAL-%'")
    suspend fun deleteLocalPlaceholder(clientId: String)

    @Query("DELETE FROM messages")
    suspend fun deleteAllMessages()
}

@Dao
interface TaskDao {
    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsertAll(items: List<TaskEntity>)

    @Query("SELECT * FROM tasks ORDER BY updatedUtc DESC")
    fun observeTasks(): Flow<List<TaskEntity>>

    @Query("SELECT * FROM tasks ORDER BY updatedUtc DESC")
    suspend fun listTasksOnce(): List<TaskEntity>

    @Query("UPDATE tasks SET state = :state, lastEvent = :lastEvent, updatedUtc = :updatedUtc WHERE taskId = :taskId")
    suspend fun updateState(taskId: String, state: String, lastEvent: String, updatedUtc: Long)
}

@Dao
interface DeviceDao {
    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsertAll(items: List<DeviceEntity>)

    @Query("DELETE FROM devices")
    suspend fun deleteAll()

    @Transaction
    suspend fun replaceAll(items: List<DeviceEntity>) {
        deleteAll()
        if (items.isNotEmpty()) upsertAll(items)
    }

    @Query("SELECT * FROM devices ORDER BY deviceId ASC")
    fun observeDevices(): Flow<List<DeviceEntity>>

    @Query("SELECT * FROM devices ORDER BY deviceId ASC")
    suspend fun listDevicesOnce(): List<DeviceEntity>
}

@Dao
interface DecisionDao {
    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsert(card: DecisionCardEntity)

    @Query("SELECT * FROM decision_cards ORDER BY expiresUtc ASC")
    fun observeAll(): Flow<List<DecisionCardEntity>>

    @Query("SELECT * FROM decision_cards WHERE decisionId = :id LIMIT 1")
    suspend fun findById(id: String): DecisionCardEntity?

    @Query("UPDATE decision_cards SET consumed = :consumed, statusExplanation = :explanation WHERE decisionId = :id")
    suspend fun updateStatus(id: String, consumed: Boolean, explanation: String)
}

@Dao
interface ThreadDao {
    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsert(thread: ChatThreadEntity)

    @Query("SELECT * FROM chat_threads ORDER BY updatedUtc DESC")
    fun observeThreads(): Flow<List<ChatThreadEntity>>

    @Query("SELECT * FROM chat_threads ORDER BY updatedUtc DESC")
    suspend fun listThreadsOnce(): List<ChatThreadEntity>

    @Query("DELETE FROM chat_threads WHERE title = 'Welcome to FRIDAY' AND threadId != 'thread-welcome-once'")
    suspend fun deleteLegacyDuplicateWelcomes()

    @Query("DELETE FROM chat_threads")
    suspend fun deleteAllThreads()
}

@Dao
interface SyncCursorDao {
    @Query("SELECT * FROM sync_cursor WHERE id = 1 LIMIT 1")
    suspend fun get(): SyncCursorEntity?

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun save(cursor: SyncCursorEntity)

    @Query("DELETE FROM sync_cursor")
    suspend fun clearAll()
}
