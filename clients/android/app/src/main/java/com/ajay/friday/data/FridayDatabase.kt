package com.ajay.friday.data

import android.content.Context
import androidx.room.Database
import androidx.room.Room
import androidx.room.RoomDatabase
import androidx.room.migration.Migration
import androidx.sqlite.db.SupportSQLiteDatabase

@Database(
    entities = [
        OutboxMessageEntity::class,
        MessageEntity::class,
        TaskEntity::class,
        DeviceEntity::class,
        DecisionCardEntity::class,
        SyncCursorEntity::class,
    ],
    version = 2,
    exportSchema = true,
)
abstract class FridayDatabase : RoomDatabase() {
    abstract fun outboxDao(): OutboxDao
    abstract fun messageDao(): MessageDao
    abstract fun taskDao(): TaskDao
    abstract fun deviceDao(): DeviceDao
    abstract fun decisionDao(): DecisionDao
    abstract fun syncCursorDao(): SyncCursorDao

    companion object {
        /** Preserves stored message and decision history cleanly when upgrading from schema v1 -> v2. */
        val MIGRATION_1_2: Migration = object : Migration(1, 2) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL("ALTER TABLE messages ADD COLUMN conflictNote TEXT")
                db.execSQL("ALTER TABLE decision_cards ADD COLUMN boundRevision TEXT NOT NULL DEFAULT 'r1'")
                db.execSQL("ALTER TABLE decision_cards ADD COLUMN decisionVersion INTEGER NOT NULL DEFAULT 1")
            }
        }

        fun openPersistent(context: Context): FridayDatabase =
            Room.databaseBuilder(context.applicationContext, FridayDatabase::class.java, "friday-companion.db")
                .addMigrations(MIGRATION_1_2)
                .build()
    }
}
